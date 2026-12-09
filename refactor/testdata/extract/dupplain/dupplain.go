// Package dupplain holds functions sharing a prefix without returns.
package dupplain

// First sums values, doubled.
func First(values []int) int {
	total := 0 // ex:first-start
	for _, value := range values {
		total += value
	}
	total *= 2 // ex:first-end
	return total + 1
}

// Second has the same prefix with its own names.
func Second(numbers []int) int {
	sum := 0
	for _, number := range numbers {
		sum += number
	}
	sum *= 2
	return sum - 1
}
