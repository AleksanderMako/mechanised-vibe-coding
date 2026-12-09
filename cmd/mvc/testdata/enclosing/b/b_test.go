package b

import (
	"testing"

	"example.com/enclosing/lib"
)

func TestRun(t *testing.T) {
	if Run() != lib.F()+2 {
		t.Fatal("Run changed")
	}
}
