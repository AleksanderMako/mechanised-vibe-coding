// Package lib declares the symbols the -group fixture refers to.
package lib

// F is used from several declarations.
func F() int { return 1 }

// G is used beside F.
func G() int { return 2 }

// Unused has no references.
func Unused() {}
