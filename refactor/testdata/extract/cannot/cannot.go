// Package cannot holds ranges that cannot be extracted.
package cannot

import "sync"

// WithDefer unlocks at the end of the function.
func WithDefer(mu *sync.Mutex) int {
	n := 1 // ex:defer-start
	mu.Lock()
	defer mu.Unlock() // ex:defer-bad
	n++               // ex:defer-end
	return n
}

// WithGoto jumps out of the range.
func WithGoto(n int) int {
	n++ // ex:goto-start
	if n > 10 {
		goto done // ex:goto-bad
	}
	n *= 2 // ex:goto-end
done:
	return n
}

// WithLabel has a labeled loop.
func WithLabel(items [][]int) int {
	sum := 0 // ex:label-start
outer: // ex:label-bad
	for _, row := range items {
		for _, item := range row {
			if item < 0 {
				continue outer
			}
			sum += item
		}
	} // ex:label-end
	return sum
}

// WithBreak breaks the loop that holds the range.
func WithBreak(items []int) int {
	total := 0
	for _, item := range items {
		total++ // ex:break-start
		if item < 0 {
			break // ex:break-bad
		}
		total += item // ex:break-end
	}
	return total
}

// WithType declares a type in the range.
func WithType(n int) int {
	n++                          // ex:type-start
	type pair struct{ a, b int } // ex:type-bad
	p := pair{n, n}              // ex:type-end
	return p.a + p.b
}

// WithTypeParam is a generic holder, which cannot be extracted from whatever the range holds.
func WithTypeParam[T any](values []T) int { // ex:generic-holder
	count := 0 // ex:generic-start
	var zero T // ex:generic-bad
	_ = zero
	count = len(values) // ex:generic-end
	return count
}
