// Package deep calls Add through use.Wrapper without importing calc.
package deep

import "example.com/signature/use"

// Deep calls the promoted Add.
func Deep(wrapper use.Wrapper) int {
	return wrapper.Add(5) // rf:add-deep
}
