// Package b holds a four statement group and two three statement groups.
package b

func ThreeB() {
	println("h1") // dup:three-b-start
	println("h2")
	println("h3") // dup:three-b-end
}

func KOne() {
	println("k1") // dup:k-one-start
	println("k2")
	println("k3") // dup:k-one-end
}

func KTwo() {
	println("k1") // dup:k-two-start
	println("k2")
	println("k3") // dup:k-two-end
}

func FourOne() {
	println("g1") // dup:four-one-start
	println("g2")
	println("g3")
	println("g4") // dup:four-one-end
}

func FourTwo() {
	println("g1") // dup:four-two-start
	println("g2")
	println("g3")
	println("g4") // dup:four-two-end
}
