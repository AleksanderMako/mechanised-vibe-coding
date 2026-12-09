package use

import (
	"testing"

	"example.com/enclosing/lib"
)

func TestUse(t *testing.T) {
	if lib.F() != 1 { // ref:test
		t.Fatal("F changed")
	}
}
