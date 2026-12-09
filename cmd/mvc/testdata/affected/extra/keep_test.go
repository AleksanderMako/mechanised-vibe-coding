package extra_test

import (
	"testing"

	"example.com/affected/extra"
)

func TestKeep(t *testing.T) {
	if extra.Keep() != 2 {
		t.Fatal("Keep() != 2")
	}
}
