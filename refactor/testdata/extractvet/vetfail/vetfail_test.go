package vetfail

import (
	"fmt"
	"testing"
)

func TestValue(t *testing.T) {
	base := Value() // ex:vet-start
	base *= 2       // ex:vet-end
	if base != 6 {
		t.Fatal(base)
	}
	// go vet rejects this format string, so the final vet of this directory fails.
	fmt.Printf("%d\n", "six")
}
