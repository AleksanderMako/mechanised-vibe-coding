package refactor

import (
	"context"
	"errors"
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
	return Extracted{}, errors.New("refactor: Extract not implemented")
}
