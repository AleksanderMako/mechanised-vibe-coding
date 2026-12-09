// Package seq holds a five statement pair whose middle three statements also occur in a third function.
package seq

func A() {
	println("s1") // dup:a-start
	println("s2") // dup:a-mid-start
	println("s3")
	println("s4") // dup:a-mid-end
	println("s5") // dup:a-end
}

func B() {
	println("s1") // dup:b-start
	println("s2") // dup:b-mid-start
	println("s3")
	println("s4") // dup:b-mid-end
	println("s5") // dup:b-end
}

func C() {
	println("c1")
	println("s2") // dup:c-mid-start
	println("s3")
	println("s4") // dup:c-mid-end
	println("c5")
}
