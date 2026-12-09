package shop_test

import (
	"testing"

	"example.com/removefield/shop"
)

func TestExternal(t *testing.T) {
	order := shop.Order{ID: 1, Note: "external"}
	order.Legacy = 2
	if order.ID != 1 {
		t.Fatal("unexpected id")
	}
}
