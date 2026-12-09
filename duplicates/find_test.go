package duplicates_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/AleksanderMako/mechanised-vibe-coding/duplicates"
)

// Definition of shape: renamed locals, comments and layout match; another package level
// variable, string literal, number spelling, called function or field breaks the match.
func TestShapeIgnoresLocalNamesButNotResolvedIdentifiers(t *testing.T) {
	root, groups := find(t, "shape", duplicates.Options{})
	assertGroups(t, root, "example.com/shape", groups, []wantGroup{
		{statements: 5, ranges: []wantRange{
			{"shape", "shape/shape.go", "Original", "original-start", "original-end"},
			{"shape", "shape/shape.go", "Renamed", "renamed-start", "renamed-end"},
		}},
		{statements: 5, ranges: []wantRange{
			{"shape", "shape/shape.go", "WidthUser", "width-start", "width-end"},
			{"shape", "shape/shape.go", "WidthUserAgain", "width-again-start", "width-again-end"},
		}},
	})
}

// Rule 4: MinStatements 0 means 3, groups shorter than the minimum are dropped, longer groups are reported whole.
func TestMinStatementsSelectsGroups(t *testing.T) {
	five := wantGroup{statements: 5, ranges: []wantRange{
		{"pairs", "pairs/pairs.go", "FiveA", "five-a-start", "five-a-end"},
		{"pairs", "pairs/pairs.go", "FiveB", "five-b-start", "five-b-end"},
	}}
	two := wantGroup{statements: 2, ranges: []wantRange{
		{"pairs", "pairs/pairs.go", "TwoA", "two-a-start", "two-a-end"},
		{"pairs", "pairs/pairs.go", "TwoB", "two-b-start", "two-b-end"},
	}}
	cases := []struct {
		min  int
		want []wantGroup
	}{
		{min: 0, want: []wantGroup{five}},
		{min: 1, want: []wantGroup{five, two}},
		{min: 2, want: []wantGroup{five, two}},
		{min: 3, want: []wantGroup{five}},
		{min: 4, want: []wantGroup{five}},
		{min: 5, want: []wantGroup{five}},
		{min: 6, want: []wantGroup{}},
	}
	for _, testCase := range cases {
		t.Run(fmt.Sprintf("min %d", testCase.min), func(t *testing.T) {
			root, groups := find(t, "minimum", duplicates.Options{MinStatements: testCase.min})
			if groups == nil {
				t.Fatal("Find returned nil, want a non-nil slice")
			}
			assertGroups(t, root, "example.com/minimum", groups, testCase.want)
		})
	}
}

// Rule 4: a negative MinStatements is an error.
func TestNegativeMinStatementsIsError(t *testing.T) {
	root := copyFixture(t, "minimum")
	groups, err := duplicates.Find(t.Context(), root, duplicates.Options{MinStatements: -1})
	if err == nil {
		t.Fatalf("want an error for MinStatements -1, got %s", describeGroups(groups))
	}
}

// Definition of group: the five statement pair is reported whole, not as a sub-range, and the
// three statement sub-range that also occurs in C is a group of its own with all three occurrences.
func TestMaximalGroupsAndSharedSubRange(t *testing.T) {
	root, groups := find(t, "maximal", duplicates.Options{})
	assertGroups(t, root, "example.com/maximal", groups, []wantGroup{
		{statements: 5, ranges: []wantRange{
			{"seq", "seq/seq.go", "A", "a-start", "a-end"},
			{"seq", "seq/seq.go", "B", "b-start", "b-end"},
		}},
		{statements: 3, ranges: []wantRange{
			{"seq", "seq/seq.go", "A", "a-mid-start", "a-mid-end"},
			{"seq", "seq/seq.go", "B", "b-mid-start", "b-mid-end"},
			{"seq", "seq/seq.go", "C", "c-mid-start", "c-mid-end"},
		}},
	})
}

// Rule 5: ranges never cross a block boundary; an inner list covered by the outer group at every
// occurrence is not reported; an inner list that also occurs elsewhere is; for and case bodies are lists.
func TestBlockBoundariesAndInnerLists(t *testing.T) {
	root, groups := find(t, "blocks", duplicates.Options{})
	file := "blocks/blocks.go"
	assertGroups(t, root, "example.com/blocks", groups, []wantGroup{
		{statements: 3, ranges: []wantRange{
			{"blocks", file, "FlatOne", "flat-one-start", "flat-one-end"},
			{"blocks", file, "FlatTwo", "flat-two-start", "flat-two-end"},
		}},
		{statements: 3, ranges: []wantRange{
			{"blocks", file, "OuterOne", "outer-one-start", "outer-one-end"},
			{"blocks", file, "OuterTwo", "outer-two-start", "outer-two-end"},
		}},
		{statements: 3, ranges: []wantRange{
			{"blocks", file, "PartOne", "part-one-start", "part-one-end"},
			{"blocks", file, "PartTwo", "part-two-start", "part-two-end"},
		}},
		{statements: 3, ranges: []wantRange{
			{"blocks", file, "PartOne", "part-one-inner-start", "part-one-inner-end"},
			{"blocks", file, "PartTwo", "part-two-inner-start", "part-two-inner-end"},
			{"blocks", file, "FlatJ", "flat-j-start", "flat-j-end"},
		}},
		{statements: 3, ranges: []wantRange{
			{"blocks", file, "LoopBody", "loop-start", "loop-end"},
			{"blocks", file, "CaseBody", "case-start", "case-end"},
		}},
	})
}

// Rule 6 and the overlap rule: ranges of one function or one list form a group when they do not
// overlap, and a self overlapping shape is taken left to right.
func TestRangesInOneFunction(t *testing.T) {
	root, groups := find(t, "samefunc", duplicates.Options{})
	file := "same/same.go"
	assertGroups(t, root, "example.com/samefunc", groups, []wantGroup{
		{statements: 3, ranges: []wantRange{
			{"same", file, "Twice", "twice-first-start", "twice-first-end"},
			{"same", file, "Twice", "twice-second-start", "twice-second-end"},
		}},
		{statements: 3, ranges: []wantRange{
			{"same", file, "Repeat", "repeat-first-start", "repeat-first-end"},
			{"same", file, "Repeat", "repeat-second-start", "repeat-second-end"},
		}},
		{statements: 3, ranges: []wantRange{
			{"same", file, "Nested", "nested-outer-start", "nested-outer-end"},
			{"same", file, "Nested", "nested-inner-start", "nested-inner-end"},
		}},
	})
}

// Rule 7: methods are Type.Method with pointers and type parameters stripped; a function literal
// reports the top level function holding it.
func TestFunctionNames(t *testing.T) {
	root, groups := find(t, "naming", duplicates.Options{})
	file := "naming/naming.go"
	assertGroups(t, root, "example.com/naming", groups, []wantGroup{
		{statements: 3, ranges: []wantRange{
			{"naming", file, "Cache.Load", "load-start", "load-end"},
			{"naming", file, "Store.Fill", "fill-start", "fill-end"},
			{"naming", file, "Store.Peek", "peek-start", "peek-end"},
			{"naming", file, "Plain", "plain-start", "plain-end"},
		}},
	})
}

// Rule 8: groups longest first, then by the first range's Package, File, StartLine; ranges by Package, File, StartLine.
func TestSortOrder(t *testing.T) {
	root, groups := find(t, "order", duplicates.Options{})
	assertGroups(t, root, "example.com/order", groups, []wantGroup{
		{statements: 5, ranges: []wantRange{
			{"a", "a/a1.go", "FiveFirst", "five-first-start", "five-first-end"},
			{"a", "a/a2.go", "FiveSecond", "five-second-start", "five-second-end"},
		}},
		{statements: 4, ranges: []wantRange{
			{"b", "b/b.go", "FourOne", "four-one-start", "four-one-end"},
			{"b", "b/b.go", "FourTwo", "four-two-start", "four-two-end"},
		}},
		{statements: 3, ranges: []wantRange{
			{"a", "a/a1.go", "ThreeA", "three-a-start", "three-a-end"},
			{"b", "b/b.go", "ThreeB", "three-b-start", "three-b-end"},
		}},
		{statements: 3, ranges: []wantRange{
			{"b", "b/b.go", "KOne", "k-one-start", "k-one-end"},
			{"b", "b/b.go", "KTwo", "k-two-start", "k-two-end"},
		}},
	})
}

// Rules 1, 7 and 9: test files and external test packages are scanned, Test is set, and a file
// shared by a package and its test variant yields each range once (solo repeats nothing).
func TestTestFilesIncludedOncePerPosition(t *testing.T) {
	root, groups := find(t, "variants", duplicates.Options{})
	assertGroups(t, root, "example.com/variants", groups, []wantGroup{
		{statements: 3, ranges: []wantRange{
			{"lib", "lib/lib.go", "Work", "work-start", "work-end"},
			{"lib", "lib/lib_test.go", "workInTest", "internal-test-start", "internal-test-end"},
			{"lib", "lib/other.go", "Other", "other-start", "other-end"},
			{"lib_test", "lib/external_test.go", "externalWork", "external-test-start", "external-test-end"},
		}},
	})
}

// Rule 1: ExcludeTests leaves out _test.go files and external test packages.
func TestExcludeTests(t *testing.T) {
	root, groups := find(t, "variants", duplicates.Options{ExcludeTests: true})
	assertGroups(t, root, "example.com/variants", groups, []wantGroup{
		{statements: 3, ranges: []wantRange{
			{"lib", "lib/lib.go", "Work", "work-start", "work-end"},
			{"lib", "lib/other.go", "Other", "other-start", "other-end"},
		}},
	})
}

// Options.Patterns restricts the scan to the named packages, relative to Root.
func TestPatternsRestrictScan(t *testing.T) {
	root, groups := find(t, "variants", duplicates.Options{Patterns: []string{"./solo"}})
	if groups == nil || len(groups) != 0 {
		t.Errorf("solo alone repeats nothing, want an empty non-nil result, got %s", describeGroups(groups))
	}
	root, groups = find(t, "order", duplicates.Options{Patterns: []string{"./b"}})
	assertGroups(t, root, "example.com/order", groups, []wantGroup{
		{statements: 4, ranges: []wantRange{
			{"b", "b/b.go", "FourOne", "four-one-start", "four-one-end"},
			{"b", "b/b.go", "FourTwo", "four-two-start", "four-two-end"},
		}},
		{statements: 3, ranges: []wantRange{
			{"b", "b/b.go", "KOne", "k-one-start", "k-one-end"},
			{"b", "b/b.go", "KTwo", "k-two-start", "k-two-end"},
		}},
	})
}

// Rule 10: nothing repeated gives an empty, non-nil result.
func TestNothingRepeatedIsEmptyNotNil(t *testing.T) {
	_, groups := find(t, "none", duplicates.Options{})
	if groups == nil {
		t.Fatal("Find returned nil, want an empty non-nil slice")
	}
	if len(groups) != 0 {
		t.Errorf("want no groups, got %s", describeGroups(groups))
	}
}

// Rule 1: a root without go.mod is an error.
func TestRootWithoutGoModIsError(t *testing.T) {
	groups, err := duplicates.Find(t.Context(), t.TempDir(), duplicates.Options{})
	if err == nil {
		t.Fatalf("want an error for a root without go.mod, got %s", describeGroups(groups))
	}
}

// Rule 2: with Strict a broken package is an error and no result is returned.
func TestStrictBrokenPackageIsError(t *testing.T) {
	root := copyFixture(t, "broken")
	groups, err := duplicates.Find(t.Context(), root, duplicates.Options{Strict: true})
	if err == nil {
		t.Fatal("want an error with Strict and a broken package")
	}
	if groups != nil {
		t.Errorf("want no result with the error, got %s", describeGroups(groups))
	}
}

// Rule 2: without Strict the broken package is scanned best effort, unresolved identifiers match
// by text, and it is logged exactly once with the promised line.
func TestBrokenPackageToleratedAndLoggedOnce(t *testing.T) {
	var lines []string
	logf := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	root, groups := find(t, "broken", duplicates.Options{Logf: logf})
	assertGroups(t, root, "example.com/broken", groups, []wantGroup{
		{statements: 3, ranges: []wantRange{
			{"bad", "bad/bad.go", "B1", "b1-start", "b1-end"},
			{"bad", "bad/bad.go", "B2", "b2-start", "b2-end"},
		}},
		{statements: 3, ranges: []wantRange{
			{"good", "good/good.go", "G1", "g1-start", "g1-end"},
			{"good", "good/good.go", "G2", "g2-start", "g2-end"},
		}},
	})
	wantPrefix := "duplicates: package example.com/broken/bad has errors, results there are best effort: "
	if len(lines) != 1 {
		t.Fatalf("want exactly one log line for the one broken package, got %d: %q", len(lines), lines)
	}
	if !strings.HasPrefix(lines[0], wantPrefix) {
		t.Errorf("log line %q does not start with %q", lines[0], wantPrefix)
	}
}

// Rule 2: a nil Logf is silent and the scan still succeeds.
func TestBrokenPackageWithNilLogf(t *testing.T) {
	_, groups := find(t, "broken", duplicates.Options{})
	if len(groups) != 2 {
		t.Errorf("want the bad and good groups, got %s", describeGroups(groups))
	}
}

// Rule 10: a cancelled context stops the run with an error.
func TestCancelledContextIsError(t *testing.T) {
	root := copyFixture(t, "shape")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := duplicates.Find(ctx, root, duplicates.Options{}); err == nil {
		t.Fatal("want an error for a cancelled context")
	}
}
