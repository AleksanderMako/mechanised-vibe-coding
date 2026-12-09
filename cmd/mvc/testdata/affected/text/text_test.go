package text_test

import (
	"testing"

	"example.com/affected/text"
)

func TestShout(t *testing.T) {
	if text.Shout("hi") != "HI!" {
		t.Fatal("Shout(hi) != HI!")
	}
}

func TestTwice(t *testing.T) {
	if text.Twice(5) != 10 {
		t.Fatal("Twice(5) != 10")
	}
}
