// Package cart writes shop.Order fields from another package.
package cart

import "example.com/removefield/shop"

// Label writes Note and Legacy and builds an Order with both.
func Label(order *shop.Order, label string) shop.Order {
	order.Note = label
	order.Legacy = 3
	return shop.Order{ID: order.ID, Note: label, Legacy: 4}
}
