package refactor_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/AleksanderMako/mechanised-vibe-coding/editset"
	"github.com/AleksanderMako/mechanised-vibe-coding/refactor"
)

// extractFixture is the main fixture module of the extract tests, module example.com/extract.
const extractFixture = "extract"

// extractMarkerLine returns the 1-based line of root/relative that ends with "// ex:<marker>".
func extractMarkerLine(t *testing.T, root, relative, marker string) int {
	t.Helper()
	found := 0
	for index, line := range strings.Split(readFile(t, root, relative), "\n") {
		if strings.HasSuffix(strings.TrimRight(line, " \t\r"), "// ex:"+marker) {
			if found != 0 {
				t.Fatalf("marker %q appears twice in %s", marker, relative)
			}
			found = index + 1
		}
	}
	if found == 0 {
		t.Fatalf("marker %q not found in %s", marker, relative)
	}
	return found
}

// extractLines returns the lines of the start and end markers in root/relative.
func extractLines(t *testing.T, root, relative, startMarker, endMarker string) (int, int) {
	t.Helper()
	return extractMarkerLine(t, root, relative, startMarker), extractMarkerLine(t, root, relative, endMarker)
}

// runExtract runs Extract on the markers of an absolute file path inside root.
func runExtract(t *testing.T, root, relative, startMarker, endMarker, newName string, opts refactor.ExtractOptions) (refactor.Extracted, error) {
	t.Helper()
	start, end := extractLines(t, root, relative, startMarker, endMarker)
	return refactor.Extract(context.Background(), root, filepath.Join(root, filepath.FromSlash(relative)), start, end, newName, opts)
}

// mustExtract runs runExtract and fails the test on an error.
func mustExtract(t *testing.T, root, relative, startMarker, endMarker, newName string, opts refactor.ExtractOptions) refactor.Extracted {
	t.Helper()
	extracted, err := runExtract(t, root, relative, startMarker, endMarker, newName, opts)
	if err != nil {
		t.Fatalf("Extract %s %s..%s: %v", relative, startMarker, endMarker, err)
	}
	return extracted
}

// parsedFile is a file parsed with comments, kept with its source so declarations can be cut out as text.
type parsedFile struct {
	fileSet *token.FileSet
	file    *ast.File
	source  []byte
}

// parseWithComments parses root/relative with comments.
func parseWithComments(t *testing.T, root, relative string) parsedFile {
	t.Helper()
	source := []byte(readFile(t, root, relative))
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, relative, source, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse %s: %v\n%s", relative, err, source)
	}
	return parsedFile{fileSet: fileSet, file: file, source: source}
}

// funcDecl finds the function or method called name; it fails the test when there is none.
func (parsed parsedFile) funcDecl(t *testing.T, name string) *ast.FuncDecl {
	t.Helper()
	for _, declaration := range parsed.file.Decls {
		if function, isFunction := declaration.(*ast.FuncDecl); isFunction && function.Name.Name == name {
			return function
		}
	}
	t.Fatalf("no function %s in:\n%s", name, parsed.source)
	return nil
}

// text returns the source of a node, comments inside it included.
func (parsed parsedFile) text(node ast.Node) string {
	return string(parsed.source[parsed.fileSet.Position(node.Pos()).Offset:parsed.fileSet.Position(node.End()).Offset])
}

// typeText prints a type expression as the file writes it.
func (parsed parsedFile) typeText(t *testing.T, expression ast.Expr) string {
	t.Helper()
	var buffer bytes.Buffer
	if err := printer.Fprint(&buffer, parsed.fileSet, expression); err != nil {
		t.Fatal(err)
	}
	return buffer.String()
}

// signature returns the parameters as "name type", one per name, and the result types, one per result.
func (parsed parsedFile) signature(t *testing.T, function *ast.FuncDecl) (params, results []string) {
	t.Helper()
	for _, field := range function.Type.Params.List {
		for _, name := range field.Names {
			params = append(params, name.Name+" "+parsed.typeText(t, field.Type))
		}
	}
	if function.Type.Results != nil {
		for _, field := range function.Type.Results.List {
			count := max(len(field.Names), 1)
			for range count {
				results = append(results, parsed.typeText(t, field.Type))
			}
		}
	}
	return params, results
}

// assertNewFunction checks rule 4 and 5: newName is a function, not a method, declared right after the holder, with these parameters and result types.
func assertNewFunction(t *testing.T, root, relative, holder, newName string, wantParams, wantResults []string) {
	t.Helper()
	parsed := parseWithComments(t, root, relative)
	function := parsed.funcDecl(t, newName)
	if function.Recv != nil {
		t.Errorf("%s is a method, want a package level function:\n%s", newName, parsed.text(function))
	}
	params, results := parsed.signature(t, function)
	if !slices.Equal(params, wantParams) {
		t.Errorf("%s parameters: want %q, got %q\n%s", newName, wantParams, params, parsed.text(function))
	}
	if !slices.Equal(results, wantResults) {
		t.Errorf("%s result types: want %q, got %q\n%s", newName, wantResults, results, parsed.text(function))
	}
	holderIndex, newIndex := -1, -1
	for index, declaration := range parsed.file.Decls {
		if function, isFunction := declaration.(*ast.FuncDecl); isFunction {
			switch function.Name.Name {
			case holder:
				holderIndex = index
			case newName:
				newIndex = index
			}
		}
	}
	if holderIndex < 0 || newIndex != holderIndex+1 {
		t.Errorf("want %s declared immediately after %s, got declaration indexes %d and %d", newName, holder, holderIndex, newIndex)
	}
}

// funcText returns the source of the function called name in root/relative.
func funcText(t *testing.T, root, relative, name string) string {
	t.Helper()
	parsed := parseWithComments(t, root, relative)
	return parsed.text(parsed.funcDecl(t, name))
}

// assertFuncContains checks that the function's source holds each fragment, ignoring whitespace differences.
func assertFuncContains(t *testing.T, root, relative, name string, fragments ...string) {
	t.Helper()
	text := funcText(t, root, relative, name)
	for _, fragment := range fragments {
		if !strings.Contains(normalizeSpace(text), normalizeSpace(fragment)) {
			t.Errorf("%s in %s: want it to contain %q, got:\n%s", name, relative, fragment, text)
		}
	}
}

// assertFuncNotContains checks that the function's source holds none of the fragments, ignoring whitespace differences.
func assertFuncNotContains(t *testing.T, root, relative, name string, fragments ...string) {
	t.Helper()
	text := funcText(t, root, relative, name)
	for _, fragment := range fragments {
		if strings.Contains(normalizeSpace(text), normalizeSpace(fragment)) {
			t.Errorf("%s in %s: want it not to contain %q, got:\n%s", name, relative, fragment, text)
		}
	}
}

// assertExtracted checks rule 12 and the Written list against the disk.
func assertExtracted(t *testing.T, root string, before tree, got refactor.Extracted, want refactor.Extracted, wantChanged []string) {
	t.Helper()
	if got.Function != want.Function {
		t.Errorf("Function: want %q, got %q", want.Function, got.Function)
	}
	if !slices.Equal(got.Inputs, want.Inputs) {
		t.Errorf("Inputs: want %q, got %q", want.Inputs, got.Inputs)
	}
	if !slices.Equal(got.Outputs, want.Outputs) {
		t.Errorf("Outputs: want %q, got %q", want.Outputs, got.Outputs)
	}
	if got.Replaced != want.Replaced {
		t.Errorf("Replaced: want %d, got %d", want.Replaced, got.Replaced)
	}
	assertWritten(t, root, before, got.Written, wantChanged, nil)
	if wantWritten := absolutePaths(root, wantChanged); !slices.Equal(got.Written, wantWritten) {
		t.Errorf("Written: want %v, got %v", wantWritten, got.Written)
	}
}

// errorNamesLine checks the error message names line as a whole number once the root path is removed.
func errorNamesLine(t *testing.T, err error, root string, line int) {
	t.Helper()
	message := strings.ReplaceAll(err.Error(), root, "ROOT")
	if !regexp.MustCompile(`\b` + strconv.Itoa(line) + `\b`).MatchString(message) {
		t.Errorf("error does not name line %d: %v", line, err)
	}
}

// Rules 4, 5, 6, 9, 12: declared outputs give a := call site, comments and blank lines inside move, comments outside stay.
func TestExtractDeclaredOutputs(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "basic/basic.go"
	start, end := extractLines(t, root, file, "declared-start", "declared-end")

	// The file is given relative to root here; the other tests pass it absolute.
	extracted, err := refactor.Extract(context.Background(), root, file, start, end, "joinParts", refactor.ExtractOptions{})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "joinParts", Inputs: []string{"prefix", "first", "last"}, Outputs: []string{"full"}, Replaced: 1,
	}, []string{file})
	assertModuleBuilds(t, root)
	assertNewFunction(t, root, file, "Join", "joinParts",
		[]string{"prefix string", "first string", "last string"}, []string{"string"})
	assertFuncContains(t, root, file, "Join",
		`prefix := "hi"
		// before comment stays
		full := joinParts(prefix, first, last)
		// after comment stays
		return full`)
	assertFuncNotContains(t, root, file, "Join", "inside comment moves", "strings.ToUpper", "upper")
	assertFuncContains(t, root, file, "joinParts",
		`full := prefix + " " + first`,
		"// inside comment moves",
		"upper := strings.ToUpper(full)",
		"full = upper + last")
	assertFuncNotContains(t, root, file, "joinParts", "before comment stays", "after comment stays")
	// Rule 9: the blank line inside the range is kept.
	lines := strings.Split(funcText(t, root, file, "joinParts"), "\n")
	for index, line := range lines {
		if strings.Contains(line, "inside comment moves") {
			if index+1 >= len(lines) || strings.TrimSpace(lines[index+1]) != "" {
				t.Errorf("blank line after the inside comment was not kept:\n%s", strings.Join(lines, "\n"))
			}
		}
	}
	// Rule 4: doc comments of the holder and of the declaration after it are untouched.
	assertContains(t, root, file,
		"// Join builds a greeting.\nfunc Join(first, last string) string {",
		"// Total sums the items and multiplies by the count of non negative ones.\nfunc Total(items []int) int {")
}

// Rules 5, 6: outputs declared before the range give an = call site and are passed by value and returned; a continue to a loop inside the range is fine.
func TestExtractAssignedOutputs(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "basic/basic.go"

	extracted := mustExtract(t, root, file, "assigned-start", "assigned-end", "accumulate", refactor.ExtractOptions{})

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "accumulate", Inputs: []string{"items", "sum", "count"}, Outputs: []string{"sum", "count"}, Replaced: 1,
	}, []string{file})
	assertModuleBuilds(t, root)
	assertNewFunction(t, root, file, "Total", "accumulate",
		[]string{"items []int", "sum int", "count int"}, []string{"int", "int"})
	assertFuncContains(t, root, file, "Total",
		"sum := 0 count := 0 sum, count = accumulate(items, sum, count) return sum * count * len(items)")
	assertFuncContains(t, root, file, "accumulate", "continue", "sum += item", "count++")
}

// Rule 6: one declared and one assigned output cannot share a call site.
func TestExtractMixedOutputsCannotBeExtracted(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)

	_, err := runExtract(t, root, "basic/basic.go", "mixed-start", "mixed-end", "doubleAndAdd", refactor.ExtractOptions{})

	assertErrorIs(t, err, refactor.ErrCannotExtract)
	if !strings.Contains(err.Error(), "outputs mix declared and assigned variables") {
		t.Errorf("want the error to explain the mix, got %v", err)
	}
	assertNotBuildError(t, err)
	assertTreeUnchanged(t, root, before)
}

// Rules 5, 6: no outputs give a bare call; a type from an import keeps the file's import name and no import is added.
func TestExtractNoOutputsBareCallKeepsImportName(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "basic/basic.go"

	extracted := mustExtract(t, root, file, "bare-start", "bare-end", "writeName", refactor.ExtractOptions{})

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "writeName", Inputs: []string{"w", "name"}, Outputs: nil, Replaced: 1,
	}, []string{file})
	if len(extracted.Outputs) != 0 {
		t.Errorf("Outputs: want none, got %q", extracted.Outputs)
	}
	assertModuleBuilds(t, root)
	assertNewFunction(t, root, file, "Report", "writeName", []string{"w iox.Writer", "name string"}, nil)
	assertFuncContains(t, root, file, "Report",
		`fmt.Fprintln(w, "start")
		writeName(w, name)
		fmt.Fprintln(w, "end")`)
	assertFuncNotContains(t, root, file, "Report", ":= writeName", "= writeName")
	var imports []string
	for _, spec := range parseWithComments(t, root, file).file.Imports {
		name := ""
		if spec.Name != nil {
			name = spec.Name.Name + " "
		}
		imports = append(imports, name+spec.Path.Value)
	}
	if want := []string{`"fmt"`, `iox "io"`, `"strings"`}; !slices.Equal(imports, want) {
		t.Errorf("imports: want %q, got %q", want, imports)
	}
}

// Rule 5: an input assigned in the range but dead after it is a plain parameter, not a pointer and not a result.
func TestExtractDeadAssignedInputIsPlainParameter(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "basic/basic.go"

	extracted := mustExtract(t, root, file, "dead-start", "dead-end", "triple", refactor.ExtractOptions{})

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "triple", Inputs: []string{"value"}, Outputs: []string{"result"}, Replaced: 1,
	}, []string{file})
	assertModuleBuilds(t, root)
	assertNewFunction(t, root, file, "Dead", "triple", []string{"value int"}, []string{"int"})
	assertFuncContains(t, root, file, "Dead", "value := limit * 2 result := triple(value) return result")
	assertFuncContains(t, root, file, "triple", "value++", "result := value * 3")
}

// Rule 10: a := that shadows an outer variable is declared in the new function and is no input.
func TestExtractShadowingDeclarationIsNoInput(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "basic/basic.go"

	extracted := mustExtract(t, root, file, "shadow-start", "shadow-end", "printTenfold", refactor.ExtractOptions{})

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "printTenfold", Inputs: []string{"base"}, Outputs: nil, Replaced: 1,
	}, []string{file})
	if len(extracted.Outputs) != 0 {
		t.Errorf("Outputs: want none, got %q", extracted.Outputs)
	}
	assertModuleBuilds(t, root)
	assertNewFunction(t, root, file, "Shadow", "printTenfold", []string{"base int"}, nil)
	assertFuncContains(t, root, file, "Shadow", "value := base + 1 if base > 0 { printTenfold(base) } return value")
	assertFuncContains(t, root, file, "printTenfold", "value := base * 10", "fmt.Println(value)")
}

// Rule 4: a method holder yields a plain function placed after the method, with the receiver as an ordinary input.
func TestExtractFromMethodTakesReceiverAsInput(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "basic/basic.go"

	extracted := mustExtract(t, root, file, "method-start", "method-end", "scaleStep", refactor.ExtractOptions{})

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "scaleStep", Inputs: []string{"n", "c"}, Outputs: []string{"next"}, Replaced: 1,
	}, []string{file})
	assertModuleBuilds(t, root)
	assertNewFunction(t, root, file, "Advance", "scaleStep", []string{"n int", "c *Counter"}, []string{"int"})
	assertFuncContains(t, root, file, "Advance", "next := scaleStep(n, c) return next")
	assertContains(t, root, file, "// Advance moves n forward by the counter's step, twice.\nfunc (c *Counter) Advance(n int) int {")
}

// Rule 7: an early return of the frame adds returned and the frame results, r0 and r1 for unnamed results.
func TestExtractEarlyReturnWithUnnamedResults(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "returns/returns.go"

	extracted := mustExtract(t, root, file, "early-start", "early-end", "parseSize", refactor.ExtractOptions{})

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "parseSize", Inputs: []string{"text"}, Outputs: []string{"n"}, Replaced: 1,
	}, []string{file})
	assertModuleBuilds(t, root)
	assertNewFunction(t, root, file, "Parse", "parseSize", []string{"text string"}, []string{"int", "bool", "*Config", "error"})
	assertFuncContains(t, root, file, "Parse",
		`n, returned, r0, r1 := parseSize(text)
		if returned {
			return r0, r1
		}
		return &Config{Size: n}, nil`)
	assertFuncContains(t, root, file, "parseSize",
		"n, err := strconv.Atoi(text)",
		"if err != nil { return n, true, nil, err }",
		"n *= 2",
		"return n, false, nil, nil")
}

// Rule 7: with named frame results the call site names them instead of r0, r1.
func TestExtractEarlyReturnWithNamedResults(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "returns/returns.go"

	extracted := mustExtract(t, root, file, "named-start", "named-end", "checkKey", refactor.ExtractOptions{})

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "checkKey", Inputs: []string{"key"}, Outputs: []string{"trimmed"}, Replaced: 1,
	}, []string{file})
	assertModuleBuilds(t, root)
	assertNewFunction(t, root, file, "Lookup", "checkKey", []string{"key string"}, []string{"string", "bool", "string", "bool"})
	assertFuncContains(t, root, file, "Lookup",
		`trimmed, returned, value, found := checkKey(key)
		if returned {
			return value, found
		}
		return trimmed + "!", true`)
	assertFuncContains(t, root, file, "checkKey",
		`return trimmed, true, "", false`,
		`return trimmed, false, "", false`)
}

// Rule 7: a frame without results gets returned only and a bare return.
func TestExtractEarlyReturnWithoutFrameResults(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "returns/returns.go"

	extracted := mustExtract(t, root, file, "void-start", "void-end", "logMessage", refactor.ExtractOptions{})

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "logMessage", Inputs: []string{"msg", "w"}, Outputs: nil, Replaced: 1,
	}, []string{file})
	if len(extracted.Outputs) != 0 {
		t.Errorf("Outputs: want none, got %q", extracted.Outputs)
	}
	assertModuleBuilds(t, root)
	assertNewFunction(t, root, file, "Log", "logMessage", []string{"msg string", "w io.Writer"}, []string{"bool"})
	assertFuncContains(t, root, file, "Log",
		`returned := logMessage(msg, w)
		if returned {
			return
		}
		fmt.Fprintln(w, "logged")`)
	assertFuncContains(t, root, file, "logMessage", "return true", "return false")
}

// Rule 7 last sentence: a range ending in a return with no outputs becomes return newName(...).
func TestExtractRangeEndingInReturn(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "returns/returns.go"

	extracted := mustExtract(t, root, file, "tail-start", "tail-end", "classifyTail", refactor.ExtractOptions{})

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "classifyTail", Inputs: []string{"n", "label"}, Outputs: nil, Replaced: 1,
	}, []string{file})
	assertModuleBuilds(t, root)
	assertNewFunction(t, root, file, "Classify", "classifyTail", []string{"n int", "label string"}, []string{"string"})
	assertFuncContains(t, root, file, "Classify", `label := "small" return classifyTail(n, label) }`)
	assertFuncNotContains(t, root, file, "Classify", "returned")
	assertFuncNotContains(t, root, file, "classifyTail", "returned")
	assertFuncContains(t, root, file, "classifyTail", `return "big"`, `return label + "!"`)
}

// Rule 8: named results assigned in the range and read only by a later bare return are outputs.
func TestExtractNamedResultsReadByBareReturnAreOutputs(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "returns/returns.go"

	extracted := mustExtract(t, root, file, "split-start", "split-end", "splitTotal", refactor.ExtractOptions{})

	if !slices.Equal(extracted.Outputs, []string{"half", "rest"}) {
		t.Errorf("Outputs: want [half rest], got %q", extracted.Outputs)
	}
	if !slices.Contains(extracted.Inputs, "total") {
		t.Errorf("Inputs: want total among them, got %q", extracted.Inputs)
	}
	if extracted.Function != "splitTotal" || extracted.Replaced != 1 {
		t.Errorf("want Function splitTotal and Replaced 1, got %+v", extracted)
	}
	assertWritten(t, root, before, extracted.Written, []string{file}, nil)
	assertModuleBuilds(t, root)
	parsed := parseWithComments(t, root, file)
	_, results := parsed.signature(t, parsed.funcDecl(t, "splitTotal"))
	if !slices.Equal(results, []string{"int", "int"}) {
		t.Errorf("splitTotal result types: want [int int], got %q", results)
	}
	assertFuncContains(t, root, file, "Split", "half, rest = splitTotal(")
	assertFuncNotContains(t, root, file, "Split", "returned")
}

// Rule 2: spans that do not cover whole statements of exactly one list, or cover none, wrap ErrBadRange.
func TestExtractBadRanges(t *testing.T) {
	const file = "basic/basic.go"
	cases := []struct {
		name  string
		lines func(t *testing.T, root string) (int, int)
	}{
		{"statement starts inside and ends outside", func(t *testing.T, root string) (int, int) {
			return extractMarkerLine(t, root, file, "spread-first"), extractMarkerLine(t, root, file, "spread-inner")
		}},
		{"statement starts before and ends inside", func(t *testing.T, root string) (int, int) {
			return extractMarkerLine(t, root, file, "spread-inner"), extractMarkerLine(t, root, file, "spread-last")
		}},
		{"multi-line call cut in the middle", func(t *testing.T, root string) (int, int) {
			line := extractMarkerLine(t, root, file, "spread-call-start")
			return line, line + 1
		}},
		{"lines of two lists", func(t *testing.T, root string) (int, int) {
			return extractMarkerLine(t, root, file, "spread-last"), extractMarkerLine(t, root, file, "after-first")
		}},
		{"reversed lines", func(t *testing.T, root string) (int, int) {
			return extractMarkerLine(t, root, file, "spread-last"), extractMarkerLine(t, root, file, "spread-first")
		}},
		{"line zero", func(t *testing.T, root string) (int, int) {
			return 0, extractMarkerLine(t, root, file, "spread-first")
		}},
		{"end beyond the file", func(t *testing.T, root string) (int, int) {
			lineCount := strings.Count(readFile(t, root, file), "\n")
			return extractMarkerLine(t, root, file, "after-first"), lineCount + 50
		}},
		{"zero statements", func(t *testing.T, root string) (int, int) {
			line := extractMarkerLine(t, root, file, "spread-comment")
			return line, line
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := copyFixture(t, extractFixture)
			before := readTree(t, root)
			start, end := testCase.lines(t, root)

			_, err := refactor.Extract(context.Background(), root, filepath.Join(root, file), start, end, "lifted", refactor.ExtractOptions{})

			assertErrorIs(t, err, refactor.ErrBadRange)
			assertNotBuildError(t, err)
			assertTreeUnchanged(t, root, before)
		})
	}
}

// Rule 3: defer, labels, goto, break to an outer loop, type declarations and generic holders cannot be extracted; the error names the offending line, the holder's for a generic holder.
func TestExtractCannotExtract(t *testing.T) {
	const file = "cannot/cannot.go"
	for _, kind := range []string{"defer", "goto", "label", "break", "type", "generic"} {
		t.Run(kind, func(t *testing.T) {
			root := copyFixture(t, extractFixture)
			before := readTree(t, root)
			// A generic holder is rejected whatever the range holds, and the error names the holder's line.
			badMarker := kind + "-bad"
			if kind == "generic" {
				badMarker = "generic-holder"
			}
			badLine := extractMarkerLine(t, root, file, badMarker)

			_, err := runExtract(t, root, file, kind+"-start", kind+"-end", "lifted", refactor.ExtractOptions{})

			assertErrorIs(t, err, refactor.ErrCannotExtract)
			assertNotBuildError(t, err)
			errorNamesLine(t, err, root, badLine)
			assertTreeUnchanged(t, root, before)
		})
	}
}

// Rule 1: names that are not identifiers wrap ErrBadName.
func TestExtractBadNames(t *testing.T) {
	for _, name := range []string{"", "1abc", "func", "_", "a-b", "two words"} {
		t.Run(fmt.Sprintf("%q", name), func(t *testing.T) {
			root := copyFixture(t, extractFixture)
			before := readTree(t, root)

			_, err := runExtract(t, root, "basic/basic.go", "declared-start", "declared-end", name, refactor.ExtractOptions{})

			assertErrorIs(t, err, refactor.ErrBadName)
			assertTreeUnchanged(t, root, before)
		})
	}
}

// Rule 1: package level declarations, import names, used predeclared names and locals in scope at the range wrap ErrConflict.
func TestExtractNameConflicts(t *testing.T) {
	cases := map[string]string{
		"Total":   "package level function",
		"Counter": "package level type",
		"strings": "import name",
		"iox":     "aliased import name",
		"len":     "predeclared function used in the package",
		"string":  "predeclared type used in the package",
		"prefix":  "local of the holder in scope at the range",
		"first":   "parameter of the holder",
	}
	for name, why := range cases {
		t.Run(name, func(t *testing.T) {
			root := copyFixture(t, extractFixture)
			before := readTree(t, root)

			_, err := runExtract(t, root, "basic/basic.go", "declared-start", "declared-end", name, refactor.ExtractOptions{})

			if !errors.Is(err, refactor.ErrConflict) {
				t.Fatalf("%s (%s): want ErrConflict, got %v", name, why, err)
			}
			assertNotBuildError(t, err)
			assertTreeUnchanged(t, root, before)
		})
	}
}

// Rule 1: a package level declaration in another file of the package conflicts too.
func TestExtractConflictWithDeclarationInAnotherFile(t *testing.T) {
	root := copyFixture(t, extractFixture)
	writeFile(t, root, "basic/extra.go", "package basic\n\nvar joinParts = 1\n")
	before := readTree(t, root)

	_, err := runExtract(t, root, "basic/basic.go", "declared-start", "declared-end", "joinParts", refactor.ExtractOptions{})

	assertErrorIs(t, err, refactor.ErrConflict)
	assertTreeUnchanged(t, root, before)
}

// Rules 11, 12: -all replaces another function's identical prefix with its own names and skips a match whose call site would return another type.
func TestExtractAllReplacesMatchesWithReturns(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "dup/dup.go"
	thirdBefore := funcText(t, root, file, "Third")

	extracted := mustExtract(t, root, file, "first-start", "first-end", "sumDoubled", refactor.ExtractOptions{All: true})

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "sumDoubled", Inputs: []string{"values"}, Outputs: []string{"total"}, Replaced: 2,
	}, []string{file})
	assertModuleBuilds(t, root)
	assertNewFunction(t, root, file, "First", "sumDoubled", []string{"values []int"}, []string{"int", "bool", "int"})
	assertFuncContains(t, root, file, "First",
		`total, returned, r0 := sumDoubled(values)
		if returned {
			return r0
		}
		return total + 1`)
	assertFuncContains(t, root, file, "Second",
		`sum, returned, r0 := sumDoubled(numbers)
		if returned {
			return r0
		}
		return sum - 1`)
	if thirdAfter := funcText(t, root, file, "Third"); thirdAfter != thirdBefore {
		t.Errorf("Third must be skipped since its frame returns float64, got:\n%s", thirdAfter)
	}
}

// Rule 11: -all covers the package's test files and skips the external test package for an unexported name.
func TestExtractAllCoversInternalTestsAndSkipsExternalTests(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "dupplain/dupplain.go"

	extracted := mustExtract(t, root, file, "first-start", "first-end", "sumDoubled", refactor.ExtractOptions{All: true})

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "sumDoubled", Inputs: []string{"values"}, Outputs: []string{"total"}, Replaced: 3,
	}, []string{file, "dupplain/internal_test.go"})
	assertModuleBuilds(t, root)
	assertNewFunction(t, root, file, "First", "sumDoubled", []string{"values []int"}, []string{"int"})
	assertFuncContains(t, root, file, "First", "total := sumDoubled(values) return total + 1")
	assertFuncContains(t, root, file, "Second", "sum := sumDoubled(numbers) return sum - 1")
	assertFuncContains(t, root, "dupplain/internal_test.go", "TestInternal", "got := sumDoubled(inputs) if got != 6")
	if readFile(t, root, "dupplain/external_test.go") != before["dupplain/external_test.go"] {
		t.Errorf("the external test package cannot see the unexported function, so it must be skipped:\n%s", readFile(t, root, "dupplain/external_test.go"))
	}
}

// Rule 11: without All only the original range is replaced.
func TestExtractWithoutAllReplacesOnlyTheRange(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "dupplain/dupplain.go"
	secondBefore := funcText(t, root, file, "Second")

	extracted := mustExtract(t, root, file, "first-start", "first-end", "sumDoubled", refactor.ExtractOptions{})

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "sumDoubled", Inputs: []string{"values"}, Outputs: []string{"total"}, Replaced: 1,
	}, []string{file})
	assertModuleBuilds(t, root)
	if secondAfter := funcText(t, root, file, "Second"); secondAfter != secondBefore {
		t.Errorf("Second changed without All:\n%s", secondAfter)
	}
}

// Stage 4 rule 1: a root without go.mod is an ordinary error.
func TestExtractRootWithoutGoMod(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "main.go", "package main\n\nfunc main() {\n\tx := 1\n\t_ = x\n}\n")
	before := readTree(t, root)

	_, err := refactor.Extract(context.Background(), root, filepath.Join(root, "main.go"), 4, 4, "lifted", refactor.ExtractOptions{})

	if err == nil {
		t.Fatal("want an error for a root without go.mod, got nil")
	}
	assertTreeUnchanged(t, root, before)
}

// A file that is in no loaded package is an ordinary error.
func TestExtractFileOutsideLoadedPackages(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)

	_, err := refactor.Extract(context.Background(), root, filepath.Join(root, "nosuch", "nosuch.go"), 3, 4, "lifted", refactor.ExtractOptions{})

	if err == nil {
		t.Fatal("want an error for a file outside every package, got nil")
	}
	assertNotBuildError(t, err)
	assertTreeUnchanged(t, root, before)
}

// Stage 9: the file's own package being broken is an ordinary error and nothing is written.
func TestExtractBrokenFilePackageIsAnError(t *testing.T) {
	root := copyFixture(t, extractFixture)
	writeFile(t, root, "basic/broken.go", "package basic\n\nvar count int = \"not a number\"\n")
	before := readTree(t, root)

	_, err := runExtract(t, root, "basic/basic.go", "declared-start", "declared-end", "joinParts", refactor.ExtractOptions{})

	if err == nil {
		t.Fatal("want an error when the file's package is broken, got nil")
	}
	assertNotBuildError(t, err)
	assertTreeUnchanged(t, root, before)
}

// Stage 9: another broken package is tolerated and logged once as refactor: ignoring package.
func TestExtractToleratesOtherBrokenPackage(t *testing.T) {
	root := copyFixture(t, extractFixture)
	writeFile(t, root, "other/broken.go", "package other\n\nvar count int = \"not a number\"\n")
	before := readTree(t, root)
	var mutex sync.Mutex
	var logged []string
	opts := refactor.ExtractOptions{Options: refactor.Options{Logf: func(format string, args ...any) {
		mutex.Lock()
		defer mutex.Unlock()
		logged = append(logged, fmt.Sprintf(format, args...))
	}}}

	extracted := mustExtract(t, root, "basic/basic.go", "declared-start", "declared-end", "joinParts", opts)

	assertWritten(t, root, before, extracted.Written, []string{"basic/basic.go"}, nil)
	found := false
	for _, line := range logged {
		if strings.HasPrefix(line, "refactor: ignoring package ") && strings.Contains(line, "example.com/extract/other") {
			found = true
		}
	}
	if !found {
		t.Errorf("want a refactor: ignoring package line for example.com/extract/other, got %q", logged)
	}
}

// Stage 4 rules 2 and 3, rule 13: a failing final build restores every file and returns *editset.BuildError with Written complete.
func TestExtractBuildFailureRestoresFiles(t *testing.T) {
	root := copyFixture(t, "extractvet")
	before := readTree(t, root)
	const file = "vetfail/vetfail_test.go"

	// The test file is written, so the directory is vetted, and go vet rejects its Printf call.
	extracted, err := runExtract(t, root, file, "vet-start", "vet-end", "doubled", refactor.ExtractOptions{})

	var buildErr *editset.BuildError
	if !errors.As(err, &buildErr) {
		t.Fatalf("want *editset.BuildError, got %T: %v", err, err)
	}
	assertTreeUnchanged(t, root, before)
	if want := absolutePaths(root, []string{file}); !slices.Equal(extracted.Written, want) {
		t.Errorf("Written after a failed build: want %v, got %v", want, extracted.Written)
	}
}

// Stage 4 rule 2: NoBuild keeps a result whose directory would not pass the final vet.
func TestExtractNoBuildSkipsTheBuild(t *testing.T) {
	root := copyFixture(t, "extractvet")
	before := readTree(t, root)
	const file = "vetfail/vetfail_test.go"
	opts := refactor.ExtractOptions{Options: refactor.Options{NoBuild: true}}

	extracted := mustExtract(t, root, file, "vet-start", "vet-end", "doubled", opts)

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "doubled", Inputs: nil, Outputs: []string{"base"}, Replaced: 1,
	}, []string{file})
	assertFuncContains(t, root, file, "TestValue", "base := doubled()")
	assertNewFunction(t, root, file, "TestValue", "doubled", nil, []string{"int"})
}

// Rules 3 and 7: a frame return before an output is declared is extractable; it returns the zero value of each output not yet declared.
func TestExtractEarlyReturnBeforeOutputDeclaration(t *testing.T) {
	const file = "returns/returns.go"
	cases := []struct {
		name       string
		holder     string
		marker     string
		late       string // the output declared after the early return
		lateType   string
		lateZero   string
		lateSource string // the moved declaration of the late output
	}{
		{"int", "FindCount", "late-int", "counts", "int", "0", "counts := count(eligible)"},
		{"slice", "FindUpper", "late-slice", "upper", "[]string", "nil", "upper := strings.Fields(strings.ToUpper(text))"},
		{"string", "FindFirst", "late-string", "first", "string", `""`, `first := strings.Join(eligible, ",")`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := copyFixture(t, extractFixture)
			before := readTree(t, root)

			extracted, err := runExtract(t, root, file, testCase.marker+"-start", testCase.marker+"-end", "lookUp", refactor.ExtractOptions{})
			if errors.Is(err, refactor.ErrCannotExtract) {
				t.Fatalf("a return before an output's declaration must be extractable, got %v", err)
			}
			if err != nil {
				t.Fatalf("Extract: %v", err)
			}

			assertExtracted(t, root, before, extracted, refactor.Extracted{
				Function: "lookUp", Inputs: []string{"ctx", "text"}, Outputs: []string{"eligible", testCase.late}, Replaced: 1,
			}, []string{file})
			assertModuleBuilds(t, root)
			assertNewFunction(t, root, file, testCase.holder, "lookUp",
				[]string{"ctx context.Context", "text string"},
				[]string{"[]string", testCase.lateType, "bool", "*Result", "error"})
			assertFuncContains(t, root, file, testCase.holder,
				"eligible, "+testCase.late+`, returned, r0, r1 := lookUp(ctx, text)
				if returned {
					return r0, r1
				}`)
			assertFuncContains(t, root, file, "lookUp",
				"eligible, err := find(ctx, text)",
				`if err != nil { return eligible, `+testCase.lateZero+`, true, nil, fmt.Errorf("wrap: %w", err) }`,
				testCase.lateSource,
				"return eligible, "+testCase.late+", false, nil, nil")
		})
	}
}

// Inputs definition and rule 7: a named result err that the range's first statement assigns is dead on entry, so it is no input.
func TestExtractNamedResultWrittenFirstIsNoInput(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "returns/returns.go"

	extracted := mustExtract(t, root, file, "named-err-start", "named-err-end", "findEligible", refactor.ExtractOptions{})

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "findEligible", Inputs: []string{"ctx", "text"}, Outputs: []string{"eligible"}, Replaced: 1,
	}, []string{file})
	assertModuleBuilds(t, root)
	assertNewFunction(t, root, file, "FindNamed", "findEligible",
		[]string{"ctx context.Context", "text string"}, []string{"[]string", "bool", "*Result", "error"})
	assertFuncContains(t, root, file, "FindNamed",
		`eligible, returned, result, err := findEligible(ctx, text)
		if returned {
			return result, err
		}
		result = &Result{E: eligible, C: count(eligible)}`)
	assertFuncContains(t, root, file, "findEligible",
		"eligible, err := find(ctx, text)",
		"if err != nil { return eligible, true, nil, err }",
		"return eligible, false, nil, nil")
}

// Inputs definition: a local the range fully reassigns before reading is no input but an output when used after.
func TestExtractFullyReassignedLocalIsOutputNotInput(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "basic/basic.go"

	extracted := mustExtract(t, root, file, "reset-start", "reset-end", "sumAgain", refactor.ExtractOptions{})

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "sumAgain", Inputs: []string{"values"}, Outputs: []string{"total"}, Replaced: 1,
	}, []string{file})
	assertModuleBuilds(t, root)
	assertNewFunction(t, root, file, "Reset", "sumAgain", []string{"values []int"}, []string{"int"})
	assertFuncContains(t, root, file, "Reset",
		`fmt.Println(total)
		total = sumAgain(values)
		return total`)
	assertFuncContains(t, root, file, "sumAgain", "total = 0", "total += value", "total *= 2")
}

// Inputs definition: a write inside a loop of the range reads what an earlier iteration wrote, so the local is an input.
func TestExtractLoopCarriedLocalIsInput(t *testing.T) {
	root := copyFixture(t, extractFixture)
	before := readTree(t, root)
	const file = "basic/basic.go"

	extracted := mustExtract(t, root, file, "loop-start", "loop-end", "addAll", refactor.ExtractOptions{})

	assertExtracted(t, root, before, extracted, refactor.Extracted{
		Function: "addAll", Inputs: []string{"values", "total"}, Outputs: []string{"total"}, Replaced: 1,
	}, []string{file})
	assertModuleBuilds(t, root)
	assertNewFunction(t, root, file, "Accumulate", "addAll", []string{"values []int", "total int"}, []string{"int"})
	assertFuncContains(t, root, file, "Accumulate",
		`total := 10
		total = addAll(values, total)
		return total`)
}
