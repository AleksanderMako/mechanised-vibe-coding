// Package app calls calc from another package.
package app

import "example.com/clisignature/calc"

// Run calls both.
func Run() int {
	return calc.Scale(5, 6) + calc.Trim(7, 8)
}
