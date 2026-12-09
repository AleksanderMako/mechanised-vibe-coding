// Package basic holds holders for plain extractions.
package basic

import (
	"fmt"
	iox "io"
	"strings"
)

// Join builds a greeting.
func Join(first, last string) string {
	prefix := "hi"
	// before comment stays
	full := prefix + " " + first // ex:declared-start
	// inside comment moves

	upper := strings.ToUpper(full)
	full = upper + last // ex:declared-end
	// after comment stays
	return full
}

// Total sums the items and multiplies by the count of non negative ones.
func Total(items []int) int {
	sum := 0
	count := 0
	for _, item := range items { // ex:assigned-start
		if item < 0 {
			continue
		}
		sum += item
		count++
	} // ex:assigned-end
	return sum * count * len(items)
}

// Mixed declares one output and assigns another.
func Mixed(n int) int {
	total := 0
	double := n * 2    // ex:mixed-start
	total = double + 1 // ex:mixed-end
	return total + double
}

// Report writes a few lines through an aliased io import.
func Report(w iox.Writer, name string) {
	fmt.Fprintln(w, "start")
	fmt.Fprintf(w, "name=%s\n", name) // ex:bare-start
	fmt.Fprintln(w, "done")           // ex:bare-end
	fmt.Fprintln(w, "end")
}

// Dead changes value in the range but never reads it afterwards.
func Dead(limit int) int {
	value := limit * 2
	value++             // ex:dead-start
	result := value * 3 // ex:dead-end
	return result
}

// Shadow declares an inner value that hides the outer one.
func Shadow(base int) int {
	value := base + 1
	if base > 0 {
		value := base * 10 // ex:shadow-start
		fmt.Println(value) // ex:shadow-end
	}
	return value
}

// Counter steps by a fixed amount.
type Counter struct {
	step int
}

// Advance moves n forward by the counter's step, twice.
func (c *Counter) Advance(n int) int {
	next := n + c.step // ex:method-start
	next *= 2          // ex:method-end
	return next
}

// Spread has statements in two lists and a multi-line call.
func Spread(values []int) int {
	sum := 0 // ex:spread-first
	for _, value := range values {
		sum += value // ex:spread-inner
	}
	// ex:spread-comment
	fmt.Println( // ex:spread-call-start
		sum,
	) // ex:spread-call-end
	return sum // ex:spread-last
}

// After follows Spread.
func After() int {
	one := 1 // ex:after-first
	return one
}

// Reset prints a first total, then recomputes it from scratch.
func Reset(values []int) int {
	total := len(values)
	fmt.Println(total)
	total = 0 // ex:reset-start
	for _, value := range values {
		total += value
	}
	total *= 2 // ex:reset-end
	return total
}

// Accumulate adds the values onto a starting total.
func Accumulate(values []int) int {
	total := 10
	for _, value := range values { // ex:loop-start
		total += value
	} // ex:loop-end
	return total
}
