package shop

import "testing"

func TestUpdate(t *testing.T) {
	var order Order
	order.Note = "test" // rf:test-note
	order.Legacy = 1
	Update(&order, []Order{{ID: 1, Note: "elided"}}, false)
	if order.ID != 0 {
		t.Fatal("unexpected id")
	}
}
