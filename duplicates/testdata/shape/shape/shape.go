// Package shape holds pairs that match despite renamed locals and comments.
package shape

var total int

var other int

// Box gives the field cases two distinct fields.
type Box struct {
	Width  int
	Height int
}

func record(label string, amount int, step int) {}

func note(label string, amount int, step int) {}

// Original is the reference sequence.
func Original(input int) int {
	count := input * 2 // dup:original-start
	count += total
	record("seen", total, 1)
	count -= 1
	return count // dup:original-end
}

// Renamed differs only in local names, comments and layout.
func Renamed(value int) int {
	// A comment before the first statement is not part of the shape.
	doubled := value * // dup:renamed-start
		2

	doubled += total /* inline comment */

	// Another comment in the middle.
	record("seen", total, 1)
	doubled -= 1
	return doubled // dup:renamed-end
}

// WidthUser reads a field in the middle statement.
func WidthUser(input int, box Box) int {
	count := input * 2 // dup:width-start
	count += total
	record("seen", box.Width, 1)
	count -= 1
	return count // dup:width-end
}

// WidthUserAgain reads the same field.
func WidthUserAgain(size int, shape Box) int {
	result := size * 2 // dup:width-again-start
	result += total
	record("seen", shape.Width, 1)
	result -= 1
	return result // dup:width-again-end
}
