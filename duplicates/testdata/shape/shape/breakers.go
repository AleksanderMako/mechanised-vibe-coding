package shape

// Each function below differs from Original in its middle statement only,
// so no run of three statements is shared with it.

// DifferentGlobal reads another package level variable.
func DifferentGlobal(input int) int {
	count := input * 2
	count += total
	record("seen", other, 1)
	count -= 1
	return count
}

// DifferentString uses another string literal.
func DifferentString(input int) int {
	count := input * 2
	count += total
	record("SEEN", total, 1)
	count -= 1
	return count
}

// DifferentNumber spells the same number another way.
func DifferentNumber(input int) int {
	count := input * 2
	count += total
	record("seen", total, 0x1)
	count -= 1
	return count
}

// DifferentFunction calls another function with the same signature.
func DifferentFunction(input int) int {
	count := input * 2
	count += total
	note("seen", total, 1)
	count -= 1
	return count
}

// HeightUser reads another field of the same struct.
func HeightUser(input int, box Box) int {
	count := input * 2
	count += total
	record("seen", box.Height, 1)
	count -= 1
	return count
}
