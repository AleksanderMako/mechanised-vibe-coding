// Package b declares Run, a name a also uses for a method.
package b

import "example.com/enclosing/lib"

// Run uses F and G.
func Run() int {
	return lib.F() + lib.G()
}
