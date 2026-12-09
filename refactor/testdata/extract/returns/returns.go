// Package returns holds ranges that return from their function.
package returns

import (
	"context"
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

// Result is what the Find functions build.
type Result struct {
	E []string
	C int
}

// find keeps the words of text that are not empty.
func find(ctx context.Context, text string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return strings.Fields(text), nil
}

// count counts the words.
func count(words []string) int { return len(words) }

// FindCount returns before counts, an int, is declared.
func FindCount(ctx context.Context, text string) (*Result, error) {
	eligible, err := find(ctx, text) // ex:late-int-start
	if err != nil {
		return nil, fmt.Errorf("wrap: %w", err)
	}
	counts := count(eligible) // ex:late-int-end
	return &Result{E: eligible, C: counts}, nil
}

// FindUpper returns before upper, a slice, is declared.
func FindUpper(ctx context.Context, text string) (*Result, error) {
	eligible, err := find(ctx, text) // ex:late-slice-start
	if err != nil {
		return nil, fmt.Errorf("wrap: %w", err)
	}
	upper := strings.Fields(strings.ToUpper(text)) // ex:late-slice-end
	return &Result{E: upper, C: len(eligible)}, nil
}

// FindFirst returns before first, a string, is declared.
func FindFirst(ctx context.Context, text string) (*Result, error) {
	eligible, err := find(ctx, text) // ex:late-string-start
	if err != nil {
		return nil, fmt.Errorf("wrap: %w", err)
	}
	first := strings.Join(eligible, ",") // ex:late-string-end
	return &Result{E: []string{first}, C: len(eligible)}, nil
}

// FindNamed assigns its named result err in the range's first statement.
func FindNamed(ctx context.Context, text string) (result *Result, err error) {
	eligible, err := find(ctx, text) // ex:named-err-start
	if err != nil {
		return nil, err
	} // ex:named-err-end
	result = &Result{E: eligible, C: count(eligible)}
	return result, nil
}
