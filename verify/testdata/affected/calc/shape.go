package calc

// Shape is anything with an area.
type Shape interface {
	Area() int
}

// Square is a Shape.
type Square struct {
	Side int
}

// Area returns the square's area.
func (s Square) Area() int {
	return s.Side * s.Side
}

// Measure returns the area of any shape through the interface.
func Measure(s Shape) int {
	return s.Area()
}
