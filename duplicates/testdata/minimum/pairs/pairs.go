// Package pairs holds one five statement pair and one two statement pair.
package pairs

func FiveA() {
	println("1") // dup:five-a-start
	println("2")
	println("3")
	println("4")
	println("5") // dup:five-a-end
}

func FiveB() {
	println("1") // dup:five-b-start
	println("2")
	println("3")
	println("4")
	println("5") // dup:five-b-end
}

func TwoA() {
	println("x") // dup:two-a-start
	println("y") // dup:two-a-end
}

func TwoB() {
	println("x") // dup:two-b-start
	println("y") // dup:two-b-end
}
