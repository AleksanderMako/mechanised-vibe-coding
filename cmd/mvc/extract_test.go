package main_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AleksanderMako/mechanised-vibe-coding/refactor"
)

// extractFile is the fixture file every extract command test works on, relative to the module root.
const extractFile = "greet/greet.go"

// extractMarker returns the 1-based line of dir/relative ending with "// ex:<marker>".
func extractMarker(t *testing.T, dir, relative, marker string) int {
	t.Helper()
	found := 0
	for index, line := range strings.Split(readFile(t, dir, relative), "\n") {
		if strings.HasSuffix(strings.TrimRight(line, " \t\r"), "// ex:"+marker) {
			if found != 0 {
				t.Fatalf("marker %q appears twice in %s", marker, relative)
			}
			found = index + 1
		}
	}
	if found == 0 {
		t.Fatalf("marker %q not found in %s", marker, relative)
	}
	return found
}

// extractRangeArg renders FILE:START-END for the Greeting range of the fixture.
func extractRangeArg(t *testing.T, module, file string) string {
	t.Helper()
	start := extractMarker(t, module, extractFile, "range-start")
	end := extractMarker(t, module, extractFile, "range-end")
	return fmt.Sprintf("%s:%d-%d", file, start, end)
}

// expectExtractUsageError checks rule 14: exit 2, nothing on stdout, the extract usage on stderr, and no file changed.
func expectExtractUsageError(t *testing.T, module string, before string, result runResult) {
	t.Helper()
	expectExit(t, result, 2)
	if strings.TrimSpace(result.stdout) != "" {
		t.Errorf("usage error printed to stdout:\n%s", result.describe())
	}
	if !strings.Contains(result.stderr, "FILE:START-END") {
		t.Errorf("usage error does not print the extract usage on stderr:\n%s", result.describe())
	}
	if readFile(t, module, extractFile) != before {
		t.Error("file changed despite the usage error")
	}
}

// Rules 14, 15: FILE:START-END with a relative file prints the signature with names only, replaced 1 and the written file.
func TestRefactorExtractRangeText(t *testing.T) {
	module := copyFixture(t, "extract")
	result := runMVC(t, module, "refactor", "extract", "-root", module, extractRangeArg(t, module, extractFile), "joinAndMeasure")
	expectExit(t, result, 0)

	lines := nonEmptyLines(result.stdout)
	want := []string{
		"func joinAndMeasure(prefix, first, last) (full, size)",
		"replaced 1",
		filepath.Join(module, "greet", "greet.go"),
	}
	var got []string
	for _, line := range lines {
		got = append(got, strings.TrimSpace(line))
	}
	if !slices.Equal(got, want) {
		t.Errorf("stdout lines: want %q, got %q\n%s", want, got, result.describe())
	}
	content := readFile(t, module, extractFile)
	if !strings.Contains(content, "full, size := joinAndMeasure(prefix, first, last)") {
		t.Errorf("range not replaced by the call:\n%s", content)
	}
	if !strings.Contains(content, "func joinAndMeasure(") {
		t.Errorf("new function missing:\n%s", content)
	}
	runGo(t, module, "vet", "./...")
}

// Rule 14: the file may be absolute.
func TestRefactorExtractAbsoluteFile(t *testing.T) {
	module := copyFixture(t, "extract")
	absolute := filepath.Join(module, filepath.FromSlash(extractFile))
	result := runMVC(t, module, "refactor", "extract", "-root", module, extractRangeArg(t, module, absolute), "joinAndMeasure")
	expectExit(t, result, 0)
	if !strings.Contains(readFile(t, module, extractFile), "full, size := joinAndMeasure(prefix, first, last)") {
		t.Errorf("range not replaced:\n%s", result.describe())
	}
	runGo(t, module, "vet", "./...")
}

// Rule 14: FILE:LINE means a single line.
func TestRefactorExtractSingleLine(t *testing.T) {
	module := copyFixture(t, "extract")
	line := extractMarker(t, module, extractFile, "single")
	result := runMVC(t, module, "refactor", "extract", "-root", module, fmt.Sprintf("%s:%d", extractFile, line), "loudly")
	expectExit(t, result, 0)

	lines := nonEmptyLines(result.stdout)
	if len(lines) < 3 || !strings.HasPrefix(strings.TrimSpace(lines[0]), "func loudly(word)") || strings.TrimSpace(lines[1]) != "replaced 1" {
		t.Errorf("want the signature line and replaced 1, got:\n%s", result.describe())
	}
	if want := filepath.Join(module, "greet", "greet.go"); len(lines) == 0 || strings.TrimSpace(lines[len(lines)-1]) != want {
		t.Errorf("want the written file %s last, got:\n%s", want, result.describe())
	}
	if !strings.Contains(readFile(t, module, extractFile), "loud := loudly(word)") {
		t.Errorf("line not replaced:\n%s", readFile(t, module, extractFile))
	}
	runGo(t, module, "vet", "./...")
}

// Rules 11, 15: -all replaces the same statements in Farewell with its own names and prints replaced 2.
func TestRefactorExtractAll(t *testing.T) {
	module := copyFixture(t, "extract")
	result := runMVC(t, module, "refactor", "extract", "-root", module, "-all", extractRangeArg(t, module, extractFile), "joinAndMeasure")
	expectExit(t, result, 0)

	lines := nonEmptyLines(result.stdout)
	if len(lines) < 2 || strings.TrimSpace(lines[1]) != "replaced 2" {
		t.Errorf("want replaced 2 on the second line, got:\n%s", result.describe())
	}
	content := readFile(t, module, extractFile)
	for _, call := range []string{"full, size := joinAndMeasure(prefix, first, last)", "whole, n := joinAndMeasure(opening, a, b)"} {
		if !strings.Contains(content, call) {
			t.Errorf("want %q in the file:\n%s", call, content)
		}
	}
	runGo(t, module, "vet", "./...")
}

// Rule 15: -json prints the refactor.Extracted.
func TestRefactorExtractJSON(t *testing.T) {
	module := copyFixture(t, "extract")
	result := runMVC(t, module, "refactor", "extract", "-root", module, "-json", extractRangeArg(t, module, extractFile), "joinAndMeasure")
	expectExit(t, result, 0)

	var extracted refactor.Extracted
	decodeJSON(t, result, &extracted)
	if extracted.Function != "joinAndMeasure" {
		t.Errorf("Function = %q, want joinAndMeasure", extracted.Function)
	}
	if want := []string{"prefix", "first", "last"}; !slices.Equal(extracted.Inputs, want) {
		t.Errorf("Inputs = %q, want %q", extracted.Inputs, want)
	}
	if want := []string{"full", "size"}; !slices.Equal(extracted.Outputs, want) {
		t.Errorf("Outputs = %q, want %q", extracted.Outputs, want)
	}
	if extracted.Replaced != 1 {
		t.Errorf("Replaced = %d, want 1", extracted.Replaced)
	}
	if want := []string{filepath.Join(module, "greet", "greet.go")}; !slices.Equal(extracted.Written, want) {
		t.Errorf("Written = %q, want %q", extracted.Written, want)
	}
}

// Rule 14: a malformed FILE:START-END argument is a usage error.
func TestRefactorExtractMalformedRangeIsUsageError(t *testing.T) {
	module := copyFixture(t, "extract")
	before := readFile(t, module, extractFile)
	for _, arg := range []string{
		extractFile,
		extractFile + ":",
		extractFile + ":x",
		extractFile + ":3-",
		extractFile + ":a-b",
		extractFile + ":3-4-5",
	} {
		t.Run(arg, func(t *testing.T) {
			result := runMVC(t, module, "refactor", "extract", "-root", module, arg, "lifted")
			expectExtractUsageError(t, module, before, result)
		})
	}
}

// Rule 14: exactly two positional arguments.
func TestRefactorExtractWrongArgumentCountIsUsageError(t *testing.T) {
	module := copyFixture(t, "extract")
	before := readFile(t, module, extractFile)
	rangeArg := extractRangeArg(t, module, extractFile)
	for name, args := range map[string][]string{
		"none":  nil,
		"one":   {rangeArg},
		"three": {rangeArg, "lifted", "extra"},
	} {
		t.Run(name, func(t *testing.T) {
			full := append([]string{"refactor", "extract", "-root", module}, args...)
			result := runMVC(t, module, full...)
			expectExtractUsageError(t, module, before, result)
		})
	}
}

// Rule 16: errors such as a name conflict, a bad range or a missing go.mod exit 2 with an mvc: line on stderr.
func TestRefactorExtractErrors(t *testing.T) {
	module := copyFixture(t, "extract")
	before := readFile(t, module, extractFile)
	rangeArg := extractRangeArg(t, module, extractFile)
	// The span runs from Greeting into Shout, so it covers statements of two lists.
	twoLists := fmt.Sprintf("%s:%d-%d", extractFile, extractMarker(t, module, extractFile, "range-start"), extractMarker(t, module, extractFile, "single"))
	cases := map[string][]string{
		"name conflict": {"-root", module, rangeArg, "Shout"},
		"bad name":      {"-root", module, rangeArg, "func"},
		"bad range":     {"-root", module, twoLists, "lifted"},
		"no go.mod":     {"-root", emptyDir(t), rangeArg, "lifted"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			result := runMVC(t, module, append([]string{"refactor", "extract"}, args...)...)
			expectOrdinaryError(t, result)
			if readFile(t, module, extractFile) != before {
				t.Error("file changed despite the error")
			}
		})
	}
}

// The action help names -all.
func TestRefactorExtractHelpMentionsAll(t *testing.T) {
	result := runMVC(t, realTempDir(t), "refactor", "extract", "-h")
	expectExit(t, result, 0)
	if !strings.Contains(result.stdout, "-all") {
		t.Errorf("extract help does not mention -all:\n%s", result.describe())
	}
}
