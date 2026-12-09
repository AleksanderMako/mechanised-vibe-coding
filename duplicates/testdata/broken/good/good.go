// Package good compiles and holds one pair.
package good

func G1() {
	println("g1") // dup:g1-start
	println("g2")
	println("g3") // dup:g1-end
}

func G2() {
	println("g1") // dup:g2-start
	println("g2")
	println("g3") // dup:g2-end
}
