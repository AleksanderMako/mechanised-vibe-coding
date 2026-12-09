// Package trimuse calls the trim functions from another package.
package trimuse

import "example.com/signature/trim"

// Run calls every trim function.
func Run(nums []int) int {
	total := trim.First(1, 2)   // rf:first-other
	total += trim.Second(3, 4)  // rf:second-other
	_ = trim.Tail("a")          // rf:tail-none
	_ = trim.Tail("b", 1, 2)    // rf:tail-list
	_ = trim.Tail("c", nums...) // rf:tail-spread
	total += trim.Blank(0, 1)   // rf:blank-other
	meter := trim.Meter{}
	total += meter.Mark("x", 1)             // rf:mark-method
	total += trim.Meter.Mark(meter, "y", 2) // rf:mark-expr
	return total + len(nums)
}
