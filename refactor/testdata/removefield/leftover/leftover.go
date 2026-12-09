// Package leftover has a write whose deletion leaves a local variable unused.
package leftover

// Box is filled by Fill.
type Box struct {
	Size  int
	Label string
}

// Fill writes Size from a local variable that nothing else uses.
func Fill(box *Box) {
	size := 2
	box.Size = size // rf:leftover
	box.Label = "filled"
}
