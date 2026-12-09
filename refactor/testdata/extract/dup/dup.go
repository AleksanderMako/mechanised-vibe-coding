// Package dup holds three functions sharing a prefix that returns.
package dup

// First sums values, doubled.
func First(values []int) int {
	total := 0 // ex:first-start
	if len(values) == 0 {
		return 0
	}
	for _, value := range values {
		total += value
	}
	total *= 2 // ex:first-end
	return total + 1
}

// Second has the same prefix with its own names.
func Second(numbers []int) int {
	sum := 0
	if len(numbers) == 0 {
		return 0
	}
	for _, number := range numbers {
		sum += number
	}
	sum *= 2
	return sum - 1
}

// Third has the same prefix but returns a float64, so its call site would differ.
func Third(items []int) float64 {
	acc := 0
	if len(items) == 0 {
		return 0
	}
	for _, item := range items {
		acc += item
	}
	acc *= 2
	return float64(acc) / 3
}
