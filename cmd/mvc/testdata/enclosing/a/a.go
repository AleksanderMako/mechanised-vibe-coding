// Package a declares Zeta before Alpha so block order is not alphabetical.
package a

import "example.com/enclosing/lib"

// Zeta uses F twice.
func Zeta() int {
	n := lib.F()
	return n + lib.F()
}

// Alpha is a variable initialised with F.
var Alpha = lib.F()

// Holder has a method that uses F.
type Holder struct{}

// Run has a pointer receiver.
func (h *Holder) Run() int {
	return lib.F()
}
