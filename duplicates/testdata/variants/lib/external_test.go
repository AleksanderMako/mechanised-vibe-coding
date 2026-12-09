package lib_test

func externalWork() {
	println("t1") // dup:external-test-start
	println("t2")
	println("t3") // dup:external-test-end
}
