// Package impure has unused parameters whose arguments have side effects.
package impure

// compute is a call, so an argument built from it is not pure.
func compute() int { return 1 }

// DropCall ignores unused.
func DropCall(v, unused int) int { return v }

// DropRecv ignores unused.
func DropRecv(v, unused int) int { return v }

// DropLit ignores unused.
func DropLit(v int, unused func()) int { return v }

// DropConv ignores unused.
func DropConv(v int, unused int64) int { return v }

// Callers passes an impure argument to each.
func Callers(ch chan int) int {
	total := DropCall(1, compute())    // rf:call
	total += DropRecv(2, <-ch)         // rf:recv
	total += DropLit(3, func() {})     // rf:lit
	total += DropConv(4, int64(total)) // rf:conv
	return total
}
