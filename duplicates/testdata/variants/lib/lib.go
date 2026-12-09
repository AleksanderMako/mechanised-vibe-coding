// Package lib holds one sequence in production, internal test and external test files.
package lib

func Work() {
	println("t1") // dup:work-start
	println("t2")
	println("t3") // dup:work-end
}
