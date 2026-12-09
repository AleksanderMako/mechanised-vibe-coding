package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/AleksanderMako/mechanised-vibe-coding/refactor"
	"github.com/AleksanderMako/mechanised-vibe-coding/symbols"
)

const refactorHelpSuffix = `
Prints the written files one per line; with -json a JSON array of strings.
Every error, such as a name conflict or a failed build, goes to stderr with
exit 2. Symbols are "import/path.Name" or "import/path.Type.Member".` + brokenPackageHelp

var refactorGroup = group{
	name:    "refactor",
	summary: "rename, move and demethodize with every reference rewritten (package refactor)",
	actions: []action{
		{
			name:     "rename",
			synopsis: "-root DIR [-pkg P]... [-no-build] [-strict] [-json] SYMBOL NEWNAME",
			help:     "Renames SYMBOL to NEWNAME everywhere it is declared and used." + refactorHelpSuffix,
			setup:    setupRefactorRename,
		},
		{
			name:     "move",
			synopsis: "-root DIR [-pkg P]... [-no-build] [-strict] [-json] -to IMPORTPATH -to-file FILE SYMBOL...",
			help:     "Moves top level SYMBOLs of one package into FILE of package IMPORTPATH." + refactorHelpSuffix,
			setup:    setupRefactorMove,
		},
		{
			name:     "extract",
			synopsis: "-root DIR [-pkg P]... [-all] [-no-build] [-strict] [-json] FILE:START-END NEWNAME",
			help: `Moves the whole statements of FILE between lines START and END (FILE:LINE
for one line) into a new package level function NEWNAME declared after the
function they came from, and replaces them with a call. Parameters are the
variables the range reads from its function, results are the variables it
defines or changes that are used afterwards; a return inside the range adds a
"returned" bool and the function's results. -all replaces every other range of
the package with the same shape (see "symbols dups") by the same call.
Prints the signature with names only, then "replaced N", then the written
files. With -json the refactor.Extracted.` + refactorHelpSuffix,
			setup: setupRefactorExtract,
		},
		{
			name:     "remove-field",
			synopsis: "-root DIR [-pkg P]... [-plan] [-no-build] [-strict] [-json] TYPE.FIELD",
			help: `Deletes struct field TYPE.FIELD (written import/path.Type.Field) together
with every write to it: the declaration, keyed and unkeyed literal elements,
and assignment statements whose only target is the field. A read, a write
with side effects, or a multi target assignment keeps the field and stops
the removal. -plan prints every use as FILE:LINE:COL<TAB>ACTION<TAB>REASON<TAB>CONTEXT
(ACTION delete-field, delete-element, delete-statement or keep; REASON read,
impure or multi for keep) and writes nothing, exit 1 when any use is kept.
Without -plan the written files are printed; when a use is kept the kept uses
are printed in the -plan format, exit 1. With -json the refactor.FieldRemoval.` + refactorHelpSuffix,
			setup: setupRefactorRemoveField,
		},
		{
			name:     "signature",
			synopsis: "-root DIR [-pkg P]... [-no-build] [-strict] [-json] (-add NAME:TYPE=DEFAULT [-at N] | -remove NAME) SYMBOL",
			help: `Changes the parameter list of function or method SYMBOL and every call
site. -add NAME:TYPE=DEFAULT inserts parameter NAME of type TYPE at index N
(-at, default -1: append) and passes DEFAULT at every call, qualified for
other packages. -remove NAME drops a parameter the body does not use and its
argument at every call; an argument with side effects stops the change.
Function values and interface methods are not supported.` + refactorHelpSuffix,
			setup: setupRefactorSignature,
		},
		{
			name:     "demethodize",
			synopsis: "-root DIR [-pkg P]... [-no-build] [-strict] [-json] TYPE.METHOD [NEWNAME]",
			help: `Turns method TYPE.METHOD (written import/path.Type.Method) into a package
level function named NEWNAME, the method name when omitted.` + refactorHelpSuffix,
			setup: setupRefactorDemethodize,
		},
	},
}

// addRefactorFlags registers the flags every refactor action shares.
func addRefactorFlags(flags *flag.FlagSet) (root *string, packages *listFlag, noBuild, strict, asJSON *bool) {
	root = addRootFlag(flags)
	packages = addPackagesFlag(flags)
	noBuild = flags.Bool("no-build", false, "skip the build after writing")
	strict = addStrictFlag(flags)
	asJSON = addJSONFlag(flags)
	return root, packages, noBuild, strict, asJSON
}

// printWritten prints the files a refactor wrote as lines or as a JSON array.
func printWritten(written []string, asJSON bool) error {
	if asJSON {
		return printJSON(written)
	}
	printLines(written)
	return nil
}

func setupRefactorRename(flags *flag.FlagSet) func(context.Context, []string) error {
	root, packages, noBuild, strict, asJSON := addRefactorFlags(flags)
	return func(ctx context.Context, args []string) error {
		if len(args) != 2 {
			return usageErrorf("want SYMBOL and NEWNAME, got %d arguments", len(args))
		}
		symbol, err := symbols.ParseSymbol(args[0])
		if err != nil {
			return err
		}
		absolute, err := absRoot(*root)
		if err != nil {
			return err
		}
		options := refactor.Options{Patterns: *packages, NoBuild: *noBuild, Strict: *strict, Logf: warn}
		written, err := refactor.Rename(ctx, absolute, symbol, args[1], options)
		if err != nil {
			return err
		}
		return printWritten(written, *asJSON)
	}
}

func setupRefactorMove(flags *flag.FlagSet) func(context.Context, []string) error {
	root, packages, noBuild, strict, asJSON := addRefactorFlags(flags)
	toImportPath := flags.String("to", "", "destination package `IMPORTPATH`")
	toFile := flags.String("to-file", "", "destination `FILE` name inside that package")
	return func(ctx context.Context, args []string) error {
		if err := requireFlags(flags, "to", "to-file"); err != nil {
			return err
		}
		if len(args) == 0 {
			return usageErrorf("want at least one SYMBOL argument")
		}
		var moving []symbols.Symbol
		for _, arg := range args {
			symbol, err := symbols.ParseSymbol(arg)
			if err != nil {
				return err
			}
			moving = append(moving, symbol)
		}
		absolute, err := absRoot(*root)
		if err != nil {
			return err
		}
		options := refactor.Options{Patterns: *packages, NoBuild: *noBuild, Strict: *strict, Logf: warn}
		written, err := refactor.Move(ctx, absolute, moving, *toImportPath, *toFile, options)
		if err != nil {
			return err
		}
		return printWritten(written, *asJSON)
	}
}

func setupRefactorDemethodize(flags *flag.FlagSet) func(context.Context, []string) error {
	root, packages, noBuild, strict, asJSON := addRefactorFlags(flags)
	return func(ctx context.Context, args []string) error {
		if len(args) != 1 && len(args) != 2 {
			return usageErrorf("want TYPE.METHOD and an optional NEWNAME, got %d arguments", len(args))
		}
		method, err := symbols.ParseSymbol(args[0])
		if err != nil {
			return err
		}
		// An empty name tells Demethodize to keep the method name.
		newName := ""
		if len(args) == 2 {
			newName = args[1]
		}
		absolute, err := absRoot(*root)
		if err != nil {
			return err
		}
		options := refactor.Options{Patterns: *packages, NoBuild: *noBuild, Strict: *strict, Logf: warn}
		written, err := refactor.Demethodize(ctx, absolute, method, newName, options)
		if err != nil {
			return err
		}
		return printWritten(written, *asJSON)
	}
}

func setupRefactorExtract(flags *flag.FlagSet) func(context.Context, []string) error {
	root, packages, noBuild, strict, asJSON := addRefactorFlags(flags)
	all := flags.Bool("all", false, "also replace every match of the range in the package")
	return func(ctx context.Context, args []string) error {
		if len(args) != 2 {
			return usageErrorf("want FILE:START-END and NEWNAME, got %d arguments", len(args))
		}
		file, startLine, endLine, err := parseLineSpan(args[0])
		if err != nil {
			return err
		}
		absolute, err := absRoot(*root)
		if err != nil {
			return err
		}
		options := refactor.ExtractOptions{
			Options: refactor.Options{Patterns: *packages, NoBuild: *noBuild, Strict: *strict, Logf: warn},
			All:     *all,
		}
		extracted, err := refactor.Extract(ctx, absolute, file, startLine, endLine, args[1], options)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(extracted)
		}
		signature := "func " + extracted.Function + "(" + strings.Join(extracted.Inputs, ", ") + ")"
		if len(extracted.Outputs) > 0 {
			signature += " (" + strings.Join(extracted.Outputs, ", ") + ")"
		}
		printLines([]string{signature, "replaced " + strconv.Itoa(extracted.Replaced)})
		printLines(extracted.Written)
		return nil
	}
}

// parseLineSpan splits FILE:START-END or FILE:LINE; a reversed span is left for Extract to reject.
func parseLineSpan(arg string) (string, int, int, error) {
	colon := strings.LastIndex(arg, ":")
	if colon <= 0 {
		return "", 0, 0, usageErrorf("want FILE:START-END or FILE:LINE, got %q", arg)
	}
	file, span := arg[:colon], arg[colon+1:]
	startText, endText, isSpan := strings.Cut(span, "-")
	if !isSpan {
		endText = startText
	}
	startLine, startErr := strconv.Atoi(startText)
	endLine, endErr := strconv.Atoi(endText)
	if startErr != nil || endErr != nil || startText == "" || startText[0] == '+' || endText[0] == '+' {
		return "", 0, 0, usageErrorf("want numeric lines in %q", arg)
	}
	return file, startLine, endLine, nil
}

func setupRefactorRemoveField(flags *flag.FlagSet) func(context.Context, []string) error {
	root, packages, noBuild, strict, asJSON := addRefactorFlags(flags)
	plan := flags.Bool("plan", false, "list every use and its action, write nothing")
	return func(ctx context.Context, args []string) error {
		if len(args) != 1 {
			return usageErrorf("want one TYPE.FIELD argument, got %d arguments", len(args))
		}
		field, err := symbols.ParseSymbol(args[0])
		if err != nil {
			return err
		}
		absolute, err := absRoot(*root)
		if err != nil {
			return err
		}
		options := refactor.Options{Patterns: *packages, NoBuild: *noBuild, Strict: *strict, Logf: warn}
		if *plan {
			removal, err := refactor.PlanRemoveField(ctx, absolute, field, options)
			if err != nil {
				return err
			}
			if *asJSON {
				err = printJSON(removal)
			} else {
				printFieldUses(removal.Uses)
			}
			if err != nil {
				return err
			}
			if len(removal.Kept()) > 0 {
				return errNegative
			}
			return nil
		}
		removal, err := refactor.RemoveField(ctx, absolute, field, options)
		if errors.Is(err, refactor.ErrFieldRead) {
			// The kept uses are the result; the error line explains why nothing was written.
			if *asJSON {
				if jsonErr := printJSON(removal); jsonErr != nil {
					return jsonErr
				}
			} else {
				printFieldUses(removal.Kept())
			}
			fmt.Fprintln(os.Stderr, "mvc: "+oneLine(err.Error()))
			return errNegative
		}
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(removal)
		}
		printLines(removal.Written)
		return nil
	}
}

// printFieldUses prints FILE:LINE:COL, ACTION, REASON and CONTEXT separated by tabs, one use per line.
func printFieldUses(uses []refactor.FieldUse) {
	for _, use := range uses {
		fmt.Printf("%s:%d:%d\t%s\t%s\t%s\n", use.File, use.Line, use.Column, use.Action, use.Reason, use.Context)
	}
}

func setupRefactorSignature(flags *flag.FlagSet) func(context.Context, []string) error {
	root, packages, noBuild, strict, asJSON := addRefactorFlags(flags)
	add := flags.String("add", "", "parameter to add as `NAME:TYPE=DEFAULT`")
	at := flags.Int("at", -1, "index `N` of the added parameter; -1 appends")
	remove := flags.String("remove", "", "`NAME` of the parameter to remove")
	return func(ctx context.Context, args []string) error {
		given := map[string]bool{}
		flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
		if given["add"] == given["remove"] {
			return usageErrorf("want exactly one of -add and -remove")
		}
		if given["remove"] && given["at"] {
			return usageErrorf("-at only applies to -add")
		}
		if len(args) != 1 {
			return usageErrorf("want one SYMBOL argument, got %d arguments", len(args))
		}
		var param refactor.Parameter
		if given["add"] {
			parsed, err := parseParameter(*add)
			if err != nil {
				return err
			}
			param = parsed
		}
		symbol, err := symbols.ParseSymbol(args[0])
		if err != nil {
			return err
		}
		absolute, err := absRoot(*root)
		if err != nil {
			return err
		}
		options := refactor.Options{Patterns: *packages, NoBuild: *noBuild, Strict: *strict, Logf: warn}
		var written []string
		if given["add"] {
			written, err = refactor.AddParameter(ctx, absolute, symbol, param, *at, options)
		} else {
			written, err = refactor.RemoveParameter(ctx, absolute, symbol, *remove, options)
		}
		if err != nil {
			return err
		}
		return printWritten(written, *asJSON)
	}
}

// parseParameter splits NAME:TYPE=DEFAULT at the first colon and the first "=" after it,
// so a default may contain "=" while a type may not.
func parseParameter(spec string) (refactor.Parameter, error) {
	name, rest, hasColon := strings.Cut(spec, ":")
	if !hasColon {
		return refactor.Parameter{}, usageErrorf("want -add NAME:TYPE=DEFAULT, %q has no colon", spec)
	}
	typeText, defaultText, hasEquals := strings.Cut(rest, "=")
	if !hasEquals {
		return refactor.Parameter{}, usageErrorf("want -add NAME:TYPE=DEFAULT, %q has no = after the type", spec)
	}
	return refactor.Parameter{Name: name, Type: typeText, Default: defaultText}, nil
}
