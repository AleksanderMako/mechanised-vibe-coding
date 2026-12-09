package refactor

import (
	"context"
	"errors"

	"github.com/AleksanderMako/mechanised-vibe-coding/symbols"
)

// Parameter describes a parameter to add.
type Parameter struct {
	Name    string // identifier
	Type    string // Go type expression as written in the function's package
	Default string // expression written at every call site
}

// ErrParameterUsed is wrapped when a removed parameter is used in the body.
var ErrParameterUsed = errors.New("parameter is used in the function body")

// AddParameter inserts param at index (0 based; -1 or len appends; before
// a variadic parameter when index is len and the function is variadic)
// and passes param.Default at every call site.
func AddParameter(ctx context.Context, root string, fn symbols.Symbol, param Parameter, index int, opts Options) ([]string, error) {
	return nil, errors.New("refactor: AddParameter not implemented")
}

// RemoveParameter removes the parameter named name, which the body must
// not use, and drops its argument at every call site.
func RemoveParameter(ctx context.Context, root string, fn symbols.Symbol, name string, opts Options) ([]string, error) {
	return nil, errors.New("refactor: RemoveParameter not implemented")
}
