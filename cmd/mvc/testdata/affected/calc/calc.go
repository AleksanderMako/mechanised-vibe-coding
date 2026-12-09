// Package calc holds small arithmetic helpers for the affected fixture.
package calc

// Limit is a fixed upper bound.
const Limit = 10

// Scale multiplies values in Scaled.
var Scale = 2

// Add returns the sum of a and b.
func Add(a, b int) int {
	return a + b
}

// Double returns twice x.
func Double(x int) int {
	return Add(x, x)
}

// Scaled returns x times Scale.
func Scaled(x int) int {
	return x * Scale
}

// Unused is reached by no test.
func Unused() int {
	return 7
}

// Box holds a counter.
type Box struct {
	N int
}

// Grow adds one to the counter.
func (b *Box) Grow() {
	b.N = Add(b.N, 1)
}

// Stack is a generic stack.
type Stack[T any] struct {
	items []T
}

// Push appends v.
func (s *Stack[T]) Push(v T) {
	s.items = append(s.items, v)
}

// Len reports the number of items.
func (s *Stack[T]) Len() int {
	return len(s.items)
}
