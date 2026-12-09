// Package use calls the calc functions from another package.
package use

import "example.com/signature/calc"

// Wrapper reaches Add through an embedded field.
type Wrapper struct {
	*calc.Counter
}

// Run calls every calc function.
func Run() int {
	counter := &calc.Counter{}
	total := calc.Scale(4, 5)                // rf:scale-other
	total += counter.Add(1)                  // rf:add-method
	total += (*calc.Counter).Add(counter, 2) // rf:add-expr
	wrapper := Wrapper{Counter: counter}
	total += wrapper.Add(3) // rf:add-embedded
	xs := []int{1, 2}
	total += calc.Sum(1, xs...) // rf:sum-spread
	total += calc.Sum(1, 2, 3)  // rf:sum-list
	total += calc.Sum(1)        // rf:sum-none
	total += int(calc.Delay(0)) // rf:delay-plain
	return total
}
