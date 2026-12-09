// Package calc declares the functions whose parameters the tests add.
package calc

import "time"

// Limit is an exported package level default.
const Limit = 10

// threshold is an unexported package level default.
const threshold = 3

// Scale multiplies a grouped pair.
func Scale(a, b int) int {
	return a * b
}

// Twice calls Scale inside its own package.
func Twice() int {
	return Scale(2, 3) // rf:scale-local
}

// Counter accumulates a total.
type Counter struct {
	total int
}

// Add adds n to the total.
func (c *Counter) Add(n int) int {
	c.total += n
	return c.total
}

// Double calls Add on its own receiver.
func (c *Counter) Double() int {
	return c.Add(c.total) // rf:add-local
}

// Sum adds a base and a variadic list.
func Sum(base int, xs ...int) int {
	total := base
	for _, x := range xs {
		total += x
	}
	return total
}

// Delay returns d unchanged.
func Delay(d time.Duration) time.Duration {
	return d
}

// later calls Delay where time is imported.
func later() time.Duration {
	return Delay(time.Millisecond) // rf:delay-local
}

// Later exports later so it is not dead.
func Later() time.Duration { return later() }

// Local is only called inside this package.
func Local(n int) int {
	return n
}

// UseLocal calls Local.
func UseLocal() int {
	return Local(4) // rf:local-call
}

// Bounded reads Limit in its body.
func Bounded(v int) int {
	return v + Limit
}

// Named has a named result.
func Named(v int) (out int) {
	out = v
	return out
}
