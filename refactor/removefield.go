package refactor

import (
	"context"
	"errors"

	"github.com/AleksanderMako/mechanised-vibe-coding/symbols"
)

// FieldUse is one use of a field and what RemoveField would do with it.
type FieldUse struct {
	symbols.Reference        // where; Kind is value for selectors and literals
	Action            string // delete-field, delete-element, delete-statement or keep
	Reason            string // for keep: read, impure or multi; empty otherwise
}

// FieldRemoval is the plan or the outcome of removing a field.
type FieldRemoval struct {
	Uses    []FieldUse // every use including the declaration, sorted like symbols.Reference
	Written []string   // files written, absolute, sorted; nil for a plan
}

// Kept reports the uses whose Action is keep, in order.
func (r FieldRemoval) Kept() []FieldUse {
	var kept []FieldUse
	for _, use := range r.Uses {
		if use.Action == "keep" {
			kept = append(kept, use)
		}
	}
	return kept
}

// ErrFieldRead is wrapped when a use keeps the field alive.
var ErrFieldRead = errors.New("the field is still read")

// PlanRemoveField lists what RemoveField would do, writing nothing.
func PlanRemoveField(ctx context.Context, root string, field symbols.Symbol, opts Options) (FieldRemoval, error) {
	return FieldRemoval{}, errors.New("refactor: PlanRemoveField not implemented")
}

// RemoveField deletes the field and every write to it, or fails with
// ErrFieldRead when any use is kept, writing nothing.
func RemoveField(ctx context.Context, root string, field symbols.Symbol, opts Options) (FieldRemoval, error) {
	return FieldRemoval{}, errors.New("refactor: RemoveField not implemented")
}
