// Package bad does not type check on purpose.
package bad

// Wrong assigns a string to an int, which the type checker rejects.
var Wrong int = "text"

func B1() {
	println("b1") // dup:b1-start
	missing("b2")
	println("b3") // dup:b1-end
}

func B2() {
	println("b1") // dup:b2-start
	missing("b2")
	println("b3") // dup:b2-end
}
