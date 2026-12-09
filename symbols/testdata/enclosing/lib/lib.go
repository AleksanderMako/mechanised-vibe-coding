// Package lib declares the symbols the enclosing fixture refers to.
package lib

// X is a type used in parameter, result, field and variable positions.
type X struct{ N int }

// F is called from every kind of declaration.
func F() int { return 1 }

// G is called beside F in a grouped variable spec.
func G() int { return 2 }

// C is used in a constant declaration.
const C = 3

// Store is a generic type whose methods are asked for as Store.*.
type Store[T any] struct{ items []T }

// Add appends one item.
func (s *Store[T]) Add(v T) { s.items = append(s.items, v) }

// Len counts the items.
func (s *Store[T]) Len() int { return len(s.items) }

// AddTwice uses Add inside a method of the generic type itself.
func (s *Store[T]) AddTwice(v T) {
	s.Add(v) // ref:lib-add-twice
	s.Add(v) // ref:lib-add-twice-again
}
