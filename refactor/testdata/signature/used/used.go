// Package used has parameters the body uses in different ways.
package used

// Read reads a.
func Read(a, b int) int { return a + b }

// Assign only assigns a.
func Assign(a int) {
	a = 2
}

// Captured uses a inside a function literal.
func Captured(a int) func() int {
	return func() int { return a }
}

// Callers keeps the functions called.
func Callers() int {
	Assign(1)
	return Read(1, 2) + Captured(3)()
}
