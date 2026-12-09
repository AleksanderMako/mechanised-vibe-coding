// Package duplicates finds statement sequences repeated across the functions
// of a module, deciding "the same" on resolved objects rather than text.
package duplicates

import (
	"context"
	"fmt"
	"sort"
)

// Options controls loading and the smallest range reported.
type Options struct {
	Patterns      []string                         // package patterns relative to Root; empty means ./...
	ExcludeTests  bool                             // leave _test.go files out
	MinStatements int                              // shortest range reported; 0 means 3
	Strict        bool                             // any broken package is an error
	Logf          func(format string, args ...any) // one line per tolerated broken package; nil means silent
}

// Range is one occurrence of a repeated statement sequence.
type Range struct {
	Package    string // import path of the package the function is in
	File       string // absolute path
	Function   string // "Name" or "Type.Method" of the top level function holding the range
	Test       bool   // the file is a _test.go file
	StartLine  int    // first line of the first statement
	EndLine    int    // last line of the last statement
	Statements int    // number of statements in the range
}

// Group is one repeated statement sequence and every place it occurs.
type Group struct {
	Statements int     // number of statements in each range
	Ranges     []Range // two or more, sorted by Package, File, StartLine
}

// defaultMinStatements is the shortest range reported when Options.MinStatements is 0.
const defaultMinStatements = 3

// Find lists every group of duplicated statement sequences of at least
// opts.MinStatements statements in the loaded packages, longest first.
func Find(ctx context.Context, root string, opts Options) ([]Group, error) {
	if opts.MinStatements < 0 {
		return nil, fmt.Errorf("duplicates: MinStatements must not be negative, got %d", opts.MinStatements)
	}
	minStatements := opts.MinStatements
	if minStatements == 0 {
		minStatements = defaultMinStatements
	}
	loaded, err := load(ctx, root, opts)
	if err != nil {
		return nil, err
	}
	lists, err := collectLists(ctx, loaded, minStatements)
	if err != nil {
		return nil, err
	}
	groups, err := findGroups(ctx, lists, minStatements)
	if err != nil {
		return nil, err
	}
	sortGroups(groups)
	emitLogLines(loaded.logLines, opts.Logf)
	return groups, nil
}

// sortGroups orders ranges within each group and then the groups themselves (rule 8).
func sortGroups(groups []Group) {
	for _, group := range groups {
		sort.SliceStable(group.Ranges, func(i, j int) bool { return rangeLess(group.Ranges[i], group.Ranges[j]) })
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].Statements != groups[j].Statements {
			return groups[i].Statements > groups[j].Statements
		}
		return rangeLess(groups[i].Ranges[0], groups[j].Ranges[0])
	})
}

// rangeLess orders ranges by Package, File and StartLine, then EndLine to stay deterministic.
func rangeLess(a, b Range) bool {
	if a.Package != b.Package {
		return a.Package < b.Package
	}
	if a.File != b.File {
		return a.File < b.File
	}
	if a.StartLine != b.StartLine {
		return a.StartLine < b.StartLine
	}
	return a.EndLine < b.EndLine
}
