package trim

import "testing"

func TestTrim(t *testing.T) {
	nums := []int{1, 2}
	if First(5, 6) != 5 { // rf:first-test
		t.Fatal("wrong first")
	}
	if Tail("t", nums...) != "t" { // rf:tail-test
		t.Fatal("wrong tail")
	}
	_ = nums
}
