// Package same repeats sequences inside one function.
package same

var counter int

var enabled bool

// Twice holds one sequence twice in the same list.
func Twice() {
	println("a") // dup:twice-first-start
	println("b")
	println("c") // dup:twice-first-end
	println("sep")
	println("a") // dup:twice-second-start
	println("b")
	println("c") // dup:twice-second-end
}

// Repeat overlaps itself; occurrences are taken left to right.
func Repeat() {
	counter++ // dup:repeat-first-start
	counter++
	counter++ // dup:repeat-first-end
	counter++ // dup:repeat-second-start
	counter++
	counter++ // dup:repeat-second-end
}

// Nested holds one sequence in its body and again in an if body.
func Nested() {
	println("m1") // dup:nested-outer-start
	println("m2")
	println("m3") // dup:nested-outer-end
	if enabled {
		println("m1") // dup:nested-inner-start
		println("m2")
		println("m3") // dup:nested-inner-end
	}
}
