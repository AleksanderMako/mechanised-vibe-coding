// Package a holds the longest group and the first range of one three statement group.
package a

func FiveFirst() {
	println("f1") // dup:five-first-start
	println("f2")
	println("f3")
	println("f4")
	println("f5") // dup:five-first-end
}

func ThreeA() {
	println("h1") // dup:three-a-start
	println("h2")
	println("h3") // dup:three-a-end
}
