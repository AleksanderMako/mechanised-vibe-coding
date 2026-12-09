// Package shop declares Order for the remove-field command tests.
package shop

// Order is what a customer buys.
type Order struct {
	ID     int
	Note   string // rf:note-decl
	Secret string // rf:secret-decl
}

// New builds an order.
func New(id int) Order {
	return Order{ID: id, Note: "new", Secret: "s"} // rf:literal
}

// Annotate writes Note and reads Secret.
func Annotate(order *Order) string {
	order.Note = "annotated" // rf:note-statement
	return order.Secret      // rf:secret-read
}
