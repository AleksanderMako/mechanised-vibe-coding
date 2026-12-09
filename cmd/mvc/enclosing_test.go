package main_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AleksanderMako/mechanised-vibe-coding/symbols"
)

// Symbols of the stage 14 fixture testdata/enclosing.
const (
	encF      = "example.com/enclosing/lib.F"
	encG      = "example.com/enclosing/lib.G"
	encUnused = "example.com/enclosing/lib.Unused"
	encPkgA   = "example.com/enclosing/a"
	encPkgB   = "example.com/enclosing/b"
)

// encBlock is one expected -group block: its header fields and how many references it holds.
type encBlock struct {
	pkg       string
	enclosing string
	count     int
}

// The blocks of refs F G over the fixture, in sorted reference order: Zeta comes before Alpha in the file.
var encBlocksFG = []encBlock{
	{encPkgA, "Zeta", 2},
	{encPkgA, "Alpha", 1},
	{encPkgA, "Holder.Run", 1},
	{encPkgB, "Run", 2},
	{encPkgB, "TestRun", 1},
}

// stage10Line renders a reference in the stage 10 rule 37 format, without the newline.
func stage10Line(ref symbols.Reference) string {
	return fmt.Sprintf("%s:%d:%d\t%s\t%s\t%s", ref.File, ref.Line, ref.Column, ref.Kind, ref.Symbol.String(), ref.Context)
}

// stage10Text renders the whole stage 10 text output of refs.
func stage10Text(refs []symbols.Reference) string {
	var text strings.Builder
	for _, ref := range refs {
		text.WriteString(stage10Line(ref) + "\n")
	}
	return text.String()
}

// groupedText renders rule 4 from the ungrouped lines, cut into blocks of the given sizes.
func groupedText(t *testing.T, lines []string, blocks []encBlock) string {
	t.Helper()
	var rendered []string
	next := 0
	for _, block := range blocks {
		if next+block.count > len(lines) {
			t.Fatalf("blocks %+v need more lines than the %d ungrouped ones", blocks, len(lines))
		}
		enclosing := block.enclosing
		if enclosing == "" {
			enclosing = "-"
		}
		var text strings.Builder
		fmt.Fprintf(&text, "%s\t%s\t%d\n", block.pkg, enclosing, block.count)
		for _, line := range lines[next : next+block.count] {
			text.WriteString("\t" + line + "\n")
		}
		rendered = append(rendered, text.String())
		next += block.count
	}
	if next != len(lines) {
		t.Fatalf("blocks %+v cover %d lines, the ungrouped output has %d", blocks, next, len(lines))
	}
	return strings.Join(rendered, "\n")
}

// refsText runs symbols refs in text mode and returns stdout, failing on a non zero exit.
func refsText(t *testing.T, module string, args ...string) string {
	t.Helper()
	result := runMVC(t, module, append([]string{"symbols", "refs", "-root", module}, args...)...)
	expectExit(t, result, 0)
	return result.stdout
}

// Rule 4: the exact -group text: headers, tab indented stage 10 lines, one empty line between blocks, blocks by first appearance.
func TestRefsGroupExactText(t *testing.T) {
	module := copyFixture(t, "enclosing")
	ungrouped := nonEmptyLines(refsText(t, module, encF, encG))
	want := groupedText(t, ungrouped, encBlocksFG)
	got := refsText(t, module, "-group", encF, encG)
	if got != want {
		t.Errorf("-group output differs:\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

// Rule 4 with stage 10 rule 32: blocks follow the sorted list, so the order of the symbols does not change them.
func TestRefsGroupIndependentOfSymbolOrder(t *testing.T) {
	module := copyFixture(t, "enclosing")
	first := refsText(t, module, "-group", encF, encG)
	second := refsText(t, module, "-group", encG, encF)
	if first != second {
		t.Errorf("symbol order changed the -group output:\n--- F G ---\n%s--- G F ---\n%s", first, second)
	}
}

// Rule 4: a single block ends with its last reference line and no empty line after it.
func TestRefsGroupSingleBlock(t *testing.T) {
	module := copyFixture(t, "enclosing")
	refs := refsJSON(t, module, encG)
	if len(refs) != 1 {
		t.Fatalf("G has exactly one reference in the fixture, got %+v", refs)
	}
	want := encPkgB + "\tRun\t1\n\t" + stage10Line(refs[0]) + "\n"
	if got := refsText(t, module, "-group", encG); got != want {
		t.Errorf("-group output for one reference:\n got %q\nwant %q", got, want)
	}
}

// Rule 4: -group combines with -no-tests; the test function's block disappears and the rest stays.
func TestRefsGroupWithNoTests(t *testing.T) {
	module := copyFixture(t, "enclosing")
	ungrouped := nonEmptyLines(refsText(t, module, "-no-tests", encF, encG))
	want := groupedText(t, ungrouped, encBlocksFG[:len(encBlocksFG)-1])
	if got := refsText(t, module, "-group", "-no-tests", encF, encG); got != want {
		t.Errorf("-group -no-tests output differs:\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

// Rules 4 and 39: an empty result prints nothing with -group too, zero blocks.
func TestRefsGroupEmptyResultPrintsNothing(t *testing.T) {
	module := copyFixture(t, "enclosing")
	if got := refsText(t, module, "-group", encUnused); got != "" {
		t.Errorf("-group with no references must print nothing, got %q", got)
	}
}

// Rule 3: without -group the text output is exactly the stage 10 lines, no headers or empty lines.
func TestRefsWithoutGroupIsUnchanged(t *testing.T) {
	module := copyFixture(t, "enclosing")
	refs := refsJSON(t, module, encF, encG)
	if len(refs) == 0 {
		t.Fatal("the fixture has references to F and G, got none")
	}
	if got, want := refsText(t, module, encF, encG), stage10Text(refs); got != want {
		t.Errorf("text output without -group differs from stage 10:\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}

// Rule 5: -json carries Enclosing on every element and ignores -group.
func TestRefsJSONCarriesEnclosingAndIgnoresGroup(t *testing.T) {
	module := copyFixture(t, "enclosing")
	plain := runMVC(t, module, "symbols", "refs", "-root", module, "-json", encF, encG)
	expectExit(t, plain, 0)
	for _, args := range [][]string{
		{"-json", "-group", encF, encG},
		{"-group", "-json", encF, encG},
	} {
		grouped := runMVC(t, module, append([]string{"symbols", "refs", "-root", module}, args...)...)
		expectExit(t, grouped, 0)
		if grouped.stdout != plain.stdout {
			t.Errorf("%v must print the same as -json alone:\n--- got ---\n%s--- want ---\n%s", args, grouped.stdout, plain.stdout)
		}
	}

	var raw []map[string]json.RawMessage
	decodeJSON(t, plain, &raw)
	if len(raw) == 0 {
		t.Fatalf("want references, got none:\n%s", plain.describe())
	}
	for index, element := range raw {
		if _, ok := element["Enclosing"]; !ok {
			t.Errorf("element %d has no Enclosing field: %s", index, plain.stdout)
		}
	}

	var refs []symbols.Reference
	decodeJSON(t, plain, &refs)
	var got []string
	for _, ref := range refs {
		got = append(got, ref.Package+" "+ref.Enclosing)
	}
	var want []string
	for _, block := range encBlocksFG {
		for range block.count {
			want = append(want, block.pkg+" "+block.enclosing)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("Package and Enclosing of the references in order:\n got %q\nwant %q", got, want)
	}
}

// Rule 6: the refs help names -group.
func TestRefsHelpNamesGroup(t *testing.T) {
	result := runMVC(t, realTempDir(t), "symbols", "refs", "-h")
	expectExit(t, result, 0)
	if !strings.Contains(result.stdout, "-group") {
		t.Errorf("refs help does not mention -group:\n%s", result.describe())
	}
}
