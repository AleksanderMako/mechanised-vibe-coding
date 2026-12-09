package refactor

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/types"
	"os"

	"golang.org/x/tools/go/packages"
)

// ExtractOptions controls Extract. Options keeps its stage 4 and 9 meaning.
type ExtractOptions struct {
	Options
	All bool // also replace every match of the range in the package
}

// Extracted is what Extract wrote.
type Extracted struct {
	Written  []string // files written, absolute, sorted
	Function string   // the name of the new function
	Inputs   []string // parameter names, in signature order
	Outputs  []string // result names, in signature order, the "returned" and holder results excluded
	Replaced int      // ranges replaced by a call, the original included
}

// Sentinel errors of Extract, wrapped in the returned errors.
var (
	ErrBadRange      = errors.New("the lines do not cover whole statements of one block")
	ErrCannotExtract = errors.New("the range cannot be extracted")
)

// Extract moves the statements of file between startLine and endLine into a
// new package level function newName and replaces them with a call.
func Extract(ctx context.Context, root, file string, startLine, endLine int, newName string, opts ExtractOptions) (Extracted, error) {
	return extract(ctx, root, file, startLine, endLine, newName, opts)
}

// extract implements Extract.
func extract(ctx context.Context, root, file string, startLine, endLine int, newName string, opts ExtractOptions) (Extracted, error) {
	if _, err := checkRoot(root); err != nil {
		return Extracted{}, err
	}
	if !isValidName(newName) {
		return Extracted{}, fmt.Errorf("refactor: %q: %w", newName, ErrBadName)
	}
	work, filename, err := loadForFile(ctx, root, opts.Options, file)
	if err != nil {
		return Extracted{}, err
	}
	pkg, astFile := work.variantFor(filename)
	if pkg == nil {
		return Extracted{}, fmt.Errorf("refactor: %s is not in a loaded package", file)
	}
	lineCount := work.fileSet.File(astFile.Pos()).LineCount()
	if startLine > endLine || startLine < 1 || endLine > lineCount {
		return Extracted{}, fmt.Errorf("refactor: lines %d-%d of %s (%d lines): %w", startLine, endLine, filename, lineCount, ErrBadRange)
	}
	list, first, last, err := selectRange(work.fileSet, astFile, startLine, endLine)
	if err != nil {
		return Extracted{}, err
	}
	target := &extractRange{pkg: pkg, file: astFile, filename: filename, list: list, first: first, last: last}
	if err := checkExtractName(work, target, newName); err != nil {
		return Extracted{}, err
	}
	if err := checkGeneric(target); err != nil {
		return Extracted{}, err
	}
	if err := checkRange(target); err != nil {
		return Extracted{}, err
	}
	flow, err := analyze(target)
	if err != nil {
		return Extracted{}, err
	}
	if reason := checkForm(target, flow); reason != "" {
		return Extracted{}, fmt.Errorf("refactor: lines %d-%d: %s: %w", startLine, endLine, reason, ErrCannotExtract)
	}
	if err := checkCallSiteNames(target, flow); err != nil {
		return Extracted{}, err
	}

	edits := newEditSet(work.fileSet)
	text, err := functionText(target, flow, newName, typeQualifier(edits, target))
	if err != nil {
		return Extracted{}, err
	}
	content, err := os.ReadFile(filename)
	if err != nil {
		return Extracted{}, fmt.Errorf("refactor: %w", err)
	}
	indent := indentOf(content, offsetOf(work.fileSet, target.start()))
	edits.replace(target.start(), target.textEnd(), extractCallSite(target, flow, newName, indent))
	holderEnd := offsetOf(work.fileSet, target.holder().End())
	edits.replaceOffsets(filename, holderEnd, holderEnd, "\n\n"+text)

	replaced := 1
	if opts.All {
		count, err := replaceMatches(ctx, work, target, flow, newName, edits)
		if err != nil {
			return Extracted{}, err
		}
		replaced += count
	}
	result := Extracted{Function: newName, Inputs: names(flow.inputs), Outputs: names(flow.outputs), Replaced: replaced}
	changes, err := buildChanges(edits)
	if err != nil {
		return result, err
	}
	result.Written, err = commit(ctx, work.root, changes, opts.Options)
	return result, err
}

// variantFor returns the package variant that analyses filename: the plain package when it holds the file.
func (w *workspace) variantFor(filename string) (*packages.Package, *ast.File) {
	for _, pkg := range w.packages {
		for _, candidate := range pkg.CompiledGoFiles {
			if candidate == filename {
				return fileIn(w.fileSet, w.variants(pkg.PkgPath), filename)
			}
		}
	}
	return nil, nil
}

// checkExtractName applies rule 1: the name must be free in the package, its files' imports,
// the predeclared names the package uses, and the locals in scope at the range.
func checkExtractName(work *workspace, r *extractRange, name string) error {
	for _, pkg := range work.packagesWithPath(r.pkg.PkgPath) {
		if pkg.Types.Scope().Lookup(name) != nil {
			return fmt.Errorf("refactor: %s is already declared in package %s: %w", name, pkg.PkgPath, ErrConflict)
		}
		for _, file := range pkg.Syntax {
			if scope := pkg.TypesInfo.Scopes[file]; scope != nil && scope.Lookup(name) != nil {
				return fmt.Errorf("refactor: %s is an import name in %s: %w", name, fileNameOf(work.fileSet, file.Pos()), ErrConflict)
			}
		}
		if predeclared := types.Universe.Lookup(name); predeclared != nil {
			for ident, used := range pkg.TypesInfo.Uses {
				if used == predeclared {
					return fmt.Errorf("refactor: %s is a predeclared name used at %s: %w", name, work.fileSet.Position(ident.Pos()), ErrConflict)
				}
			}
		}
	}
	if inner := r.pkg.Types.Scope().Innermost(r.start()); inner != nil {
		if _, object := inner.LookupParent(name, r.start()); object != nil && object.Pos() >= r.holder().Pos() && object.Pos() < r.holder().End() {
			return fmt.Errorf("refactor: %s is a local in scope at line %d: %w", name, r.pkg.Fset.Position(r.start()).Line, ErrConflict)
		}
	}
	return nil
}
