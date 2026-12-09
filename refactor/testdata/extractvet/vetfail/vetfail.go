// Package vetfail builds but its test file does not pass go vet.
package vetfail

// Value is used by the test.
func Value() int { return 3 }
