// Package blocks checks that ranges stay inside one statement list.
package blocks

var enabled bool

var mode int

// CrossBlock holds x1 x2 x3 only across an if boundary.
func CrossBlock() {
	if enabled {
		println("x1")
		println("x2")
	}
	println("x3")
}

func FlatOne() {
	println("x1") // dup:flat-one-start
	println("x2")
	println("x3") // dup:flat-one-end
}

func FlatTwo() {
	println("x1") // dup:flat-two-start
	println("x2")
	println("x3") // dup:flat-two-end
}

// OuterOne and OuterTwo repeat an if whose body is covered by the outer group.
func OuterOne() {
	println("o1") // dup:outer-one-start
	if enabled {
		println("i1")
		println("i2")
		println("i3")
	}
	println("o2") // dup:outer-one-end
}

func OuterTwo() {
	println("o1") // dup:outer-two-start
	if enabled {
		println("i1")
		println("i2")
		println("i3")
	}
	println("o2") // dup:outer-two-end
}

// PartOne and PartTwo repeat an if whose body also occurs in FlatJ.
func PartOne() {
	println("p1") // dup:part-one-start
	if enabled {
		println("j1") // dup:part-one-inner-start
		println("j2")
		println("j3") // dup:part-one-inner-end
	}
	println("p2") // dup:part-one-end
}

func PartTwo() {
	println("p1") // dup:part-two-start
	if enabled {
		println("j1") // dup:part-two-inner-start
		println("j2")
		println("j3") // dup:part-two-inner-end
	}
	println("p2") // dup:part-two-end
}

func FlatJ() {
	println("j1") // dup:flat-j-start
	println("j2")
	println("j3") // dup:flat-j-end
}

// LoopBody and CaseBody share a list inside a for body and a switch case.
func LoopBody() {
	for range 3 {
		println("k1") // dup:loop-start
		println("k2")
		println("k3") // dup:loop-end
	}
}

func CaseBody() {
	switch mode {
	case 1:
		println("k1") // dup:case-start
		println("k2")
		println("k3") // dup:case-end
	}
}
