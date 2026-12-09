package main_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AleksanderMako/mechanised-vibe-coding/duplicates"
)

// dupsRange is one expected occurrence in the dups fixture: file, function and the markers on its first and last line.
type dupsRange struct {
	file     string
	function string
	start    string
	end      string
}

// dupsMarkerLine returns the 1-based line in dir/relative ending with "// dup:<marker>".
func dupsMarkerLine(t *testing.T, dir, relative, marker string) int {
	t.Helper()
	found := 0
	for index, line := range strings.Split(readFile(t, dir, relative), "\n") {
		if strings.HasSuffix(strings.TrimRight(line, " \t\r"), "// dup:"+marker) {
			if found != 0 {
				t.Fatalf("marker %q appears more than once in %s", marker, relative)
			}
			found = index + 1
		}
	}
	if found == 0 {
		t.Fatalf("marker %q not found in %s", marker, relative)
	}
	return found
}

// dupsFixtureGroups is what the dups fixture holds with test files: a pair of four, a triple of three in p, a pair of three in q.
var dupsFixtureGroups = [][]dupsRange{
	{
		{"p/p.go", "Alpha", "alpha-start", "alpha-end"},
		{"p/p.go", "Beta", "beta-start", "beta-end"},
	},
	{
		{"p/p.go", "Gamma", "gamma-start", "gamma-end"},
		{"p/p.go", "Delta", "delta-start", "delta-end"},
		{"p/p_test.go", "epsilon", "epsilon-start", "epsilon-end"},
	},
	{
		{"q/q.go", "Zeta", "zeta-start", "zeta-end"},
		{"q/q.go", "Eta", "eta-start", "eta-end"},
	},
}

// dupsStatements is the statement count of each group of dupsFixtureGroups.
var dupsStatements = []int{4, 3, 3}

// dupsExpectedText renders rule 12's text for the fixture; fileName turns a fixture relative path into the printed FILE.
func dupsExpectedText(t *testing.T, module string, fileName func(string) string) string {
	t.Helper()
	var blocks []string
	for index, group := range dupsFixtureGroups {
		lines := []string{fmt.Sprintf("%d\t%d", dupsStatements[index], len(group))}
		for _, r := range group {
			lines = append(lines, fmt.Sprintf("\t%s:%d-%d\t%s", fileName(r.file),
				dupsMarkerLine(t, module, r.file, r.start), dupsMarkerLine(t, module, r.file, r.end), r.function))
		}
		blocks = append(blocks, strings.Join(lines, "\n"))
	}
	return strings.Join(blocks, "\n\n")
}

// Rules 12 and 13: one block per group, header STATEMENTS<TAB>OCCURRENCES, tab indented
// FILE:START-END<TAB>FUNCTION lines, one empty line between blocks, none at the end, exit 1.
func TestSymbolsDupsText(t *testing.T) {
	module := copyFixture(t, "dups")
	result := runMVC(t, module, "symbols", "dups", "-root", module)
	expectExit(t, result, 1)
	if strings.HasSuffix(result.stdout, "\n\n") {
		t.Errorf("stdout ends with an empty line:\n%s", result.describe())
	}
	got := strings.TrimSuffix(result.stdout, "\n")
	absolute := dupsExpectedText(t, module, func(relative string) string { return filepath.Join(module, filepath.FromSlash(relative)) })
	relative := dupsExpectedText(t, module, func(relative string) string { return filepath.FromSlash(relative) })
	if got != absolute && got != relative {
		t.Errorf("text output differs\n--- got ---\n%s\n--- want ---\n%s\n%s", got, absolute, result.describe())
	}
}

// Rule 13: -json prints the []duplicates.Group with the same exit code.
func TestSymbolsDupsJSON(t *testing.T) {
	module := copyFixture(t, "dups")
	result := runMVC(t, module, "symbols", "dups", "-root", module, "-json")
	expectExit(t, result, 1)
	var groups []duplicates.Group
	decodeJSON(t, result, &groups)
	if len(groups) != len(dupsFixtureGroups) {
		t.Fatalf("want %d groups, got %d:\n%s", len(dupsFixtureGroups), len(groups), result.describe())
	}
	for index, group := range groups {
		if group.Statements != dupsStatements[index] {
			t.Errorf("group %d: want %d statements, got %d", index, dupsStatements[index], group.Statements)
		}
		want := dupsFixtureGroups[index]
		if len(group.Ranges) != len(want) {
			t.Errorf("group %d: want %d ranges, got %d", index, len(want), len(group.Ranges))
			continue
		}
		for rangeIndex, r := range group.Ranges {
			expected := want[rangeIndex]
			wantFile := filepath.Join(module, filepath.FromSlash(expected.file))
			wantStart := dupsMarkerLine(t, module, expected.file, expected.start)
			wantEnd := dupsMarkerLine(t, module, expected.file, expected.end)
			if r.File != wantFile || r.StartLine != wantStart || r.EndLine != wantEnd || r.Function != expected.function {
				t.Errorf("group %d range %d: got %s:%d-%d %s, want %s:%d-%d %s", index, rangeIndex,
					r.File, r.StartLine, r.EndLine, r.Function, wantFile, wantStart, wantEnd, expected.function)
			}
			if r.Test != strings.HasSuffix(expected.file, "_test.go") {
				t.Errorf("group %d range %d: Test = %v for %s", index, rangeIndex, r.Test, expected.file)
			}
		}
	}
}

// Rule 13: no group found exits 0, text prints nothing and -json prints [].
func TestSymbolsDupsNoneFound(t *testing.T) {
	module := copyFixture(t, "dups")
	text := runMVC(t, module, "symbols", "dups", "-root", module, "-min", "100")
	expectExit(t, text, 0)
	if strings.TrimSpace(text.stdout) != "" {
		t.Errorf("no groups must print nothing:\n%s", text.describe())
	}
	asJSON := runMVC(t, module, "symbols", "dups", "-root", module, "-min", "100", "-json")
	expectExit(t, asJSON, 0)
	if strings.TrimSpace(asJSON.stdout) != "[]" {
		t.Errorf("want [] for no groups:\n%s", asJSON.describe())
	}
}

// Rule 11: -min sets MinStatements; -min 4 keeps only the four statement group.
func TestSymbolsDupsMin(t *testing.T) {
	module := copyFixture(t, "dups")
	result := runMVC(t, module, "symbols", "dups", "-root", module, "-min", "4", "-json")
	expectExit(t, result, 1)
	var groups []duplicates.Group
	decodeJSON(t, result, &groups)
	if len(groups) != 1 || groups[0].Statements != 4 {
		t.Errorf("want only the four statement group:\n%s", result.describe())
	}
}

// Rule 11: -no-tests drops the occurrence in p_test.go; -pkg restricts the packages.
func TestSymbolsDupsNoTestsAndPkg(t *testing.T) {
	module := copyFixture(t, "dups")
	noTests := runMVC(t, module, "symbols", "dups", "-root", module, "-no-tests", "-json")
	expectExit(t, noTests, 1)
	var groups []duplicates.Group
	decodeJSON(t, noTests, &groups)
	if len(groups) != 3 || len(groups[1].Ranges) != 2 {
		t.Fatalf("want three groups with the test occurrence dropped:\n%s", noTests.describe())
	}
	for _, group := range groups {
		for _, r := range group.Ranges {
			if r.Test {
				t.Errorf("-no-tests reported a test range %+v", r)
			}
		}
	}

	onlyQ := runMVC(t, module, "symbols", "dups", "-root", module, "-pkg", "./q", "-json")
	expectExit(t, onlyQ, 1)
	var qGroups []duplicates.Group
	decodeJSON(t, onlyQ, &qGroups)
	if len(qGroups) != 1 || qGroups[0].Ranges[0].Package != "example.com/dups/q" {
		t.Errorf("want only the q group:\n%s", onlyQ.describe())
	}
}

// Rule 11: a negative -min and a positional argument are usage errors with exit 2.
func TestSymbolsDupsUsageErrors(t *testing.T) {
	module := copyFixture(t, "dups")
	cases := []struct {
		name string
		args []string
	}{
		{"negative min", []string{"symbols", "dups", "-root", module, "-min", "-1"}},
		{"positional argument", []string{"symbols", "dups", "-root", module, "./p"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			expectUsageError(t, runMVC(t, module, testCase.args...))
		})
	}
}

// Rule 1 of stage 11 through the CLI: a root without go.mod is an ordinary error.
func TestSymbolsDupsRootWithoutGoMod(t *testing.T) {
	noModule := emptyDir(t)
	expectOrdinaryError(t, runMVC(t, noModule, "symbols", "dups", "-root", noModule))
	expectOrdinaryError(t, runMVC(t, noModule, "symbols", "dups", "-root", noModule, "-json"))
}

// Rule 11: without -strict broken packages give warnings only; with -strict they are an error.
func TestSymbolsDupsTolerance(t *testing.T) {
	module := copyTolerance(t)
	tolerated := runMVC(t, module, "symbols", "dups", "-root", module, "-min", "100")
	expectExit(t, tolerated, 0)
	expectWarningsOnly(t, tolerated, warningPrefix+"duplicates: package ")

	strict := runMVC(t, module, "symbols", "dups", "-root", module, "-min", "100", "-strict")
	expectSingleErrorLine(t, strict, false)
}

// Rule 14: the action help names the shape rule; the group usage lists the action.
func TestSymbolsDupsHelp(t *testing.T) {
	help := runMVC(t, realTempDir(t), "symbols", "dups", "-h")
	expectExit(t, help, 0)
	lower := strings.ToLower(help.stdout)
	for _, fragment := range []string{"local", "names do not matter", "resolve"} {
		if !strings.Contains(lower, fragment) {
			t.Errorf("dups help does not mention %q:\n%s", fragment, help.describe())
		}
	}
	group := runMVC(t, realTempDir(t), "symbols", "-h")
	expectExit(t, group, 0)
	if !strings.Contains(group.stdout, "dups") {
		t.Errorf("symbols usage does not list dups:\n%s", group.describe())
	}
}
