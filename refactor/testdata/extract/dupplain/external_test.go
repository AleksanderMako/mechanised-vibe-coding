package dupplain_test

import "testing"

func TestExternal(t *testing.T) {
	inputs := []int{1, 2}
	got := 0
	for _, input := range inputs {
		got += input
	}
	got *= 2
	if got != 6 {
		t.Fatal(got)
	}
}
