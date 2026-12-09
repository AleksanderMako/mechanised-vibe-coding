// Package model declares Record, whose Score field is used in every way the plan knows.
package model

// Record is a scored entry.
type Record struct {
	Name  string
	Score int `json:"score"` // rf:decl
	Rank  int
}

// compute is a call, so a value built from it is not pure.
func compute() int { return 7 }

// use takes a value so a read can be a call argument.
func use(value int) int { return value }

// pointerTo is a call that yields the record, so a target through it is not pure.
func pointerTo(record *Record) *Record { return record }

// Build exercises every literal and assignment form.
func Build(other int) (Record, int) {
	pure := Record{Name: "a", Score: 1}           // rf:keyed-pure
	impure := Record{Name: "b", Score: compute()} // rf:keyed-impure
	unkeyed := Record{"c", 2, 3}                  // rf:unkeyed
	pure.Score = 4                                // rf:assign
	pure.Score += 5                               // rf:add-assign
	pure.Score++                                  // rf:inc
	pure.Score = int(int64(other))                // rf:conversion
	pure.Score = compute()                        // rf:assign-impure
	pure.Score, other = 6, 7                      // rf:multi
	pointerTo(&impure).Score = 8                  // rf:impure-target
	sum := unkeyed.Score + 1                      // rf:read-expr
	sum += use(impure.Score)                      // rf:read-arg
	pointer := &pure
	sum += pointer.Score // rf:read-pointer
	return pure, sum + other + unkeyed.Rank
}
