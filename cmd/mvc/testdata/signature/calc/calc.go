// Package calc declares the functions whose parameters the CLI tests change.
package calc

// Scale multiplies a grouped pair.
func Scale(a, b int) int {
	return a * b
}

// Trim ignores b.
func Trim(a, b int) int {
	return a
}

// Use calls both inside the package.
func Use() int {
	return Scale(1, 2) + Trim(3, 4)
}
