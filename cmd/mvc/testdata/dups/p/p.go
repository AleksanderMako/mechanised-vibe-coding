// Package p holds a four statement pair and a three statement sequence also found in its test file.
package p

func Alpha() {
	println("a1") // dup:alpha-start
	println("a2")
	println("a3")
	println("a4") // dup:alpha-end
}

func Beta() {
	println("a1") // dup:beta-start
	println("a2")
	println("a3")
	println("a4") // dup:beta-end
}

func Gamma() {
	println("c1") // dup:gamma-start
	println("c2")
	println("c3") // dup:gamma-end
}

func Delta() {
	println("c1") // dup:delta-start
	println("c2")
	println("c3") // dup:delta-end
}
