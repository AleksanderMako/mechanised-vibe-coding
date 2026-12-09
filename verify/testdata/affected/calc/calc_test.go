package calc

import "testing"

func TestAdd(t *testing.T) {
	if Add(2, 3) != 5 {
		t.Fatal("Add(2, 3) != 5")
	}
}

func TestDouble(t *testing.T) {
	if Double(4) != 8 {
		t.Fatal("Double(4) != 8")
	}
}

func TestGrow(t *testing.T) {
	box := &Box{}
	box.Grow()
	if box.N != 1 {
		t.Fatalf("box.N = %d, want 1", box.N)
	}
}

func TestLimit(t *testing.T) {
	if Limit < 1 {
		t.Fatal("Limit must be positive")
	}
}

func TestScaled(t *testing.T) {
	if Scaled(3) != 3*Scale {
		t.Fatal("Scaled(3) != 3*Scale")
	}
}

func TestStack(t *testing.T) {
	var stack Stack[int]
	stack.Push(1)
	if stack.Len() != 1 {
		t.Fatal("stack.Len() != 1")
	}
}

func TestArea(t *testing.T) {
	if (Square{Side: 2}).Area() != 4 {
		t.Fatal("area of a 2 square != 4")
	}
}

func TestMeasure(t *testing.T) {
	if Measure(Square{Side: 3}) != 9 {
		t.Fatal("measure of a 3 square != 9")
	}
}

func TestNothing(t *testing.T) {
	if len("abc") != 3 {
		t.Fatal("len is broken")
	}
}
