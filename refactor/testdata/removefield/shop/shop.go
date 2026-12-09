// Package shop declares Order, whose Note and Legacy fields are only ever written.
package shop

// DefaultName is a package level variable, not a field.
var DefaultName = "shop"

// Order is what a customer buys.
type Order struct {
	ID int
	// Note is free text nobody reads.
	Note          string // rf:note-decl
	Legacy, Count int
	Total         int
}

// Describe is a method, not a field.
func (order Order) Describe() string { return DefaultName }

// Single builds orders with single line and multi line literals.
func Single() []Order {
	last := Order{ID: 1, Note: "last"}
	first := Order{Note: "first", ID: 2}
	middle := Order{ID: 3, Note: "middle", Total: 4}
	legacyLast := Order{ID: 5, Legacy: 6}
	legacyFirst := Order{Legacy: 7, Count: 8}
	unkeyed := Order{9, "unkeyed", 10, 11, 12}
	multi := Order{
		ID:     13,
		Note:   "multi",
		Legacy: 14,
		Count:  15,
	}
	spread := Order{
		16,
		"spread",
		17,
		18,
		19,
	}
	return []Order{last, first, middle, legacyLast, legacyFirst, unkeyed, multi, spread}
}

// Update writes Note and Legacy with statements only.
func Update(order *Order, orders []Order, flag bool) {
	order.Note = "statement" // rf:note-statement
	order.Note += "!"
	order.Legacy++
	order.Legacy = 20 // rf:legacy-statement
	orders[0].Note = "indexed"
	if flag {
		order.Note = "only" // rf:only
	}
	order.Total = order.Count + order.ID
}
