// Package greet holds the holders of the extract command tests.
package greet

import "strings"

// Greeting builds a greeting and its length.
func Greeting(first, last string) (string, int) {
	prefix := "hi"
	full := prefix + " " + first + " " + last // ex:range-start
	size := len(full)                         // ex:range-end
	return strings.ToUpper(full), size
}

// Farewell has the same statements as Greeting with its own names.
func Farewell(a, b string) (string, int) {
	opening := "bye"
	whole := opening + " " + a + " " + b
	n := len(whole)
	return whole, n
}

// Shout makes a word loud.
func Shout(word string) string {
	loud := strings.ToUpper(word) // ex:single
	return loud + "!"
}
