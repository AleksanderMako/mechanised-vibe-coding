// Package trim has unused parameters to remove.
package trim

// First ignores b.
func First(a, b int) int {
	return a
}

// Second ignores a.
func Second(a, b int) int {
	return b
}

// Tail ignores its variadic xs.
func Tail(label string, xs ...int) string {
	return label
}

// Blank has one blank parameter.
func Blank(_ int, v int) int {
	return v
}

// Blanks has two blank parameters.
func Blanks(_, _ int) int {
	return 0
}

// Meter has a method with an unused parameter.
type Meter struct{}

// Mark ignores label.
func (m Meter) Mark(label string, n int) int {
	return n
}

// Local calls every function inside the package.
func Local(nums []int) int {
	total := First(1, 2+total0) // rf:first-local
	total += Second(3, 4)       // rf:second-local
	_ = Tail("local", 1)        // rf:tail-local
	total += Blank(5, 6)        // rf:blank-local
	total += Blanks(7, 8)
	return total + len(nums)
}

// total0 is a package level value used in a pure argument.
var total0 = 1
