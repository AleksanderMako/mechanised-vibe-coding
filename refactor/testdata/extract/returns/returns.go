// Package returns holds ranges that return from their function.
package returns

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Config is what Parse builds.
type Config struct {
	Size int
}

// Parse reads a size and doubles it.
func Parse(text string) (*Config, error) {
	if text == "" {
		return nil, errors.New("empty")
	}
	n, err := strconv.Atoi(text) // ex:early-start
	if err != nil {
		return nil, err
	}
	n *= 2 // ex:early-end
	return &Config{Size: n}, nil
}

// Lookup trims the key and rejects an empty one.
func Lookup(key string) (value string, found bool) {
	trimmed := strings.TrimSpace(key) // ex:named-start
	if trimmed == "" {
		return "", false
	} // ex:named-end
	return trimmed + "!", true
}

// Log writes msg unless it is empty.
func Log(w io.Writer, msg string) {
	if msg == "" { // ex:void-start
		return
	}
	fmt.Fprintln(w, msg) // ex:void-end
	fmt.Fprintln(w, "logged")
}

// Classify labels n.
func Classify(n int) string {
	label := "small"
	if n > 100 { // ex:tail-start
		return "big"
	}
	return label + "!" // ex:tail-end
}

// Split halves total into its named results.
func Split(total int) (half int, rest int) {
	if total > 0 { // ex:split-start
		half = total / 2
		rest = total - half
	} // ex:split-end
	return
}
