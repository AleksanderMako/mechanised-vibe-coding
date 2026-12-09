package calc_test

import (
	"testing"

	"example.com/signature/calc"
)

func TestExternal(t *testing.T) {
	counter := &calc.Counter{}
	if calc.Scale(1, 1) != 1 { // rf:scale-external
		t.Fatal("wrong product")
	}
	if counter.Add(9) != 9 { // rf:add-external
		t.Fatal("wrong total")
	}
}
