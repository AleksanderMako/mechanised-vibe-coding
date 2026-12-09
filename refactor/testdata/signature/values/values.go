// Package values holds functions whose signature cannot change: value uses, interfaces, generics.
package values

// apply calls f, so a function passed to it is a value use.
func apply(f func(int, int) int, v int) int { return f(v, 0) }

// Passed is passed where a function type is expected.
func Passed(v, unused int) int { return v }

// UsePassed passes Passed as a value.
func UsePassed() int {
	return apply(Passed, 1) // rf:passed-value
}

// Assigned is stored in a variable.
func Assigned(v, unused int) int { return v }

// hook holds Assigned as a value.
var hook = Assigned // rf:assigned-value

// Hooked calls through hook.
func Hooked() int { return hook(1, 2) }

// Box has methods used as values.
type Box struct{}

// Fetch is used as a method value.
func (Box) Fetch(v, unused int) int { return v }

// Put is used as a method expression that is not called.
func (Box) Put(v, unused int) int { return v }

// UseMethodValue takes the method value Box{}.Fetch.
func UseMethodValue() int {
	get := Box{}.Fetch // rf:method-value
	return get(1, 2)
}

// UseMethodExpression takes the method expression Box.Put without calling it.
func UseMethodExpression() int {
	put := Box.Put // rf:method-expression
	return put(Box{}, 1, 2)
}

// Pair returns two values.
func Pair() (int, int) { return 1, 2 }

// Both takes two values.
func Both(a, unused int) int { return a }

// UseMulti passes a multi value call.
func UseMulti() int {
	return Both(Pair()) // rf:multi
}

// Getter is used as a type below.
type Getter interface {
	Get(v, unused int) int
}

// Impl implements Getter.
type Impl struct{}

// Get satisfies Getter.
func (Impl) Get(v, unused int) int { return v }

// getter uses Getter as a type with Impl.
var getter Getter = Impl{}

// UseGetter calls through the interface and directly.
func UseGetter() int { return getter.Get(1, 2) + Impl{}.Get(3, 4) }

// Hook is a variable holding a function literal.
var Hook = func(v, unused int) int { return v }

// UseHook calls Hook.
func UseHook() int { return Hook(1, 2) }

// Map is a generic function.
func Map[T any](v T, unused int) T { return v }

// UseMap calls Map.
func UseMap() int { return Map(1, 2) }

// Stack is a generic type.
type Stack[T any] struct {
	items []T
}

// Push is a method of a generic type.
func (s *Stack[T]) Push(v T, unused int) {
	s.items = append(s.items, v)
}

// UseStack calls Push.
func UseStack() int {
	stack := &Stack[int]{}
	stack.Push(1, 2)
	return len(stack.items)
}

// Plain is a type, not a function.
type Plain int
