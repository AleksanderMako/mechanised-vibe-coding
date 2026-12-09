// Package use refers to lib from every kind of top level declaration.
package use

import "example.com/enclosing/lib"

// Plain is a plain function.
func Plain() int {
	return lib.F() // ref:plain
}

// Value has a value receiver method.
type Value struct{}

// Get has a value receiver.
func (v Value) Get() int {
	return lib.F() // ref:value-recv
}

// Ptr has a pointer receiver method.
type Ptr struct{}

// Get has a pointer receiver.
func (p *Ptr) Get() int { // ref:ptr-recv-list
	return lib.F() // ref:ptr-recv
}

// Store is a generic type of this package, distinct from lib.Store.
type Store[T any] struct{ items []T }

// Method has a generic pointer receiver.
func (s *Store[T]) Method() int { // ref:generic-recv-list
	return lib.F() // ref:generic-recv
}

// Outer holds the reference inside a function literal.
func Outer() func() int {
	return func() int {
		return lib.F() // ref:literal
	}
}

// Params refers to lib.X in its parameter and result lists.
func Params(
	x lib.X, // ref:param
) (
	y lib.X, // ref:result
) {
	return x
}

// T refers to lib.X in a struct field.
type T struct {
	f lib.X // ref:type-field
}

var x = lib.F() // ref:var

var a, b = lib.F(), lib.G() // ref:grouped

var (
	blockFirst  = lib.F() // ref:block-first
	blockSecond = lib.G() // ref:block-second
)

var typed lib.X // ref:var-type

var handler = func() int {
	return lib.F() // ref:var-literal
}

const k = lib.C // ref:const

// UseStore calls the methods of the generic lib.Store.
func UseStore() int {
	var s lib.Store[int]
	s.Add(1)       // ref:store-add
	return s.Len() // ref:store-len
}
