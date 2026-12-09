// Package duplicates finds statement sequences repeated across the functions
// of a module, deciding "the same" on resolved objects rather than text.
package duplicates

import (
	"context"
	"errors"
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

// Find lists every group of duplicated statement sequences of at least
// opts.MinStatements statements in the loaded packages, longest first.
func Find(ctx context.Context, root string, opts Options) ([]Group, error) {
	return nil, errors.New("duplicates: not implemented")
}
