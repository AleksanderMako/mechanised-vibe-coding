// Package report uses model.Record from another package, through embedding too.
package report

import "example.com/removefield/model"

// Wrapper embeds Record, so Score is promoted and Record is an embedded field.
type Wrapper struct {
	model.Record
	Extra int
}

// Promoted reads Score through the embedded Record.
func Promoted(wrapper Wrapper) int {
	return wrapper.Score + wrapper.Extra // rf:promoted
}

// Elsewhere writes Score from another package.
func Elsewhere(record *model.Record) {
	record.Score = 9 // rf:other-package
}

// Literal builds a Record from another package.
func Literal() model.Record {
	return model.Record{Name: "d", Score: 10} // rf:other-literal
}
