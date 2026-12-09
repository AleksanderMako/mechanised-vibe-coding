package calc

import "testing"

func TestScale(t *testing.T) {
	if Scale(7, 8) != 56 { // rf:scale-test
		t.Fatal("wrong product")
	}
}
