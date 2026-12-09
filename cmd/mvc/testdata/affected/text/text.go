// Package text builds strings and depends on calc.
package text

import (
	"strings"

	"example.com/affected/calc"
)

// Shout upper-cases s and adds an exclamation mark.
func Shout(s string) string {
	return strings.ToUpper(s) + "!"
}

// Twice doubles n through calc.
func Twice(n int) int {
	return calc.Double(n)
}
