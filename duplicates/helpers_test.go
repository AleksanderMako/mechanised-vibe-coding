package duplicates_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AleksanderMako/mechanised-vibe-coding/duplicates"
)

// copyFixture copies testdata/<name> into a fresh temp dir and returns its symlink free absolute path.
func copyFixture(t *testing.T, name string) string {
	t.Helper()
	source := filepath.Join("testdata", name)
	target := filepath.Join(t.TempDir(), name)
	err := filepath.WalkDir(source, func(walkedPath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, walkedPath)
		if err != nil {
			return err
		}
		destination := filepath.Join(target, relative)
		if entry.IsDir() {
			return os.MkdirAll(destination, 0o755)
		}
		content, err := os.ReadFile(walkedPath)
		if err != nil {
			return err
		}
		return os.WriteFile(destination, content, 0o644)
	})
	if err != nil {
		t.Fatalf("copy fixture %s: %v", name, err)
	}
	// Temp dirs on macOS sit behind a symlink; resolving it keeps path comparisons stable.
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatalf("resolve fixture path: %v", err)
	}
	return resolved
}

// markerLine returns the 1-based line in root/relative ending with "// dup:<marker>", so fixture edits never break line numbers.
func markerLine(t *testing.T, root, relative, marker string) int {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
	if err != nil {
		t.Fatalf("read %s: %v", relative, err)
	}
	found := 0
	for index, line := range strings.Split(string(content), "\n") {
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

// wantRange is one expected occurrence: the fixture file, the function, and the markers on its first and last line.
type wantRange struct {
	pkg      string // import path relative to the module path, e.g. "lib" or "lib_test"
	file     string // slash separated, relative to the fixture root
	function string
	start    string // marker on the first line of the first statement
	end      string // marker on the last line of the last statement
}

// wantGroup is one expected group with its ranges in the promised order.
type wantGroup struct {
	statements int
	ranges     []wantRange
}

// resolveWant turns markers into the exact groups Find must return.
func resolveWant(t *testing.T, root, modulePath string, want []wantGroup) []duplicates.Group {
	t.Helper()
	groups := make([]duplicates.Group, 0, len(want))
	for _, group := range want {
		resolved := duplicates.Group{Statements: group.statements}
		for _, expected := range group.ranges {
			resolved.Ranges = append(resolved.Ranges, duplicates.Range{
				Package:    modulePath + "/" + expected.pkg,
				File:       filepath.Join(root, filepath.FromSlash(expected.file)),
				Function:   expected.function,
				Test:       strings.HasSuffix(expected.file, "_test.go"),
				StartLine:  markerLine(t, root, expected.file, expected.start),
				EndLine:    markerLine(t, root, expected.file, expected.end),
				Statements: group.statements,
			})
		}
		groups = append(groups, resolved)
	}
	return groups
}

// describeGroups renders groups one range per line for failure messages.
func describeGroups(groups []duplicates.Group) string {
	var builder strings.Builder
	for _, group := range groups {
		fmt.Fprintf(&builder, "group of %d statements, %d ranges\n", group.Statements, len(group.Ranges))
		for _, r := range group.Ranges {
			fmt.Fprintf(&builder, "\t%s %s:%d-%d %s test=%v statements=%d\n", r.Package, r.File, r.StartLine, r.EndLine, r.Function, r.Test, r.Statements)
		}
	}
	if builder.Len() == 0 {
		return "(no groups)\n"
	}
	return builder.String()
}

// assertGroups checks got equals the wanted groups exactly, order included, after the generic invariants.
func assertGroups(t *testing.T, root, modulePath string, got []duplicates.Group, want []wantGroup) {
	t.Helper()
	assertInvariants(t, got)
	expected := resolveWant(t, root, modulePath, want)
	if !slices.EqualFunc(got, expected, func(a, b duplicates.Group) bool {
		return a.Statements == b.Statements && slices.Equal(a.Ranges, b.Ranges)
	}) {
		t.Errorf("groups differ\n--- got ---\n%s--- want ---\n%s", describeGroups(got), describeGroups(expected))
	}
}

// assertInvariants checks what the contract promises of every result: sizes, absolute files, order, no overlap, no repeats.
func assertInvariants(t *testing.T, groups []duplicates.Group) {
	t.Helper()
	seen := make(map[string]bool)
	for groupIndex, group := range groups {
		if len(group.Ranges) < 2 {
			t.Errorf("group %d has %d ranges, want two or more", groupIndex, len(group.Ranges))
		}
		for rangeIndex, r := range group.Ranges {
			if !filepath.IsAbs(r.File) {
				t.Errorf("range File must be absolute, got %q", r.File)
			}
			if r.Statements != group.Statements {
				t.Errorf("range %s:%d has %d statements, its group %d", r.File, r.StartLine, r.Statements, group.Statements)
			}
			key := fmt.Sprintf("%s:%d-%d", r.File, r.StartLine, r.EndLine)
			if seen[key] {
				t.Errorf("range %s reported twice", key)
			}
			seen[key] = true
			if rangeIndex > 0 {
				previous := group.Ranges[rangeIndex-1]
				if rangeLess(r, previous) {
					t.Errorf("ranges out of order in group %d: %s:%d before %s:%d", groupIndex, previous.File, previous.StartLine, r.File, r.StartLine)
				}
				if previous.File == r.File && previous.EndLine >= r.StartLine {
					t.Errorf("ranges overlap in group %d: %s:%d-%d and %d-%d", groupIndex, r.File, previous.StartLine, previous.EndLine, r.StartLine, r.EndLine)
				}
			}
		}
		if groupIndex > 0 && groupLess(group, groups[groupIndex-1]) {
			t.Errorf("groups out of order: group %d sorts before group %d", groupIndex, groupIndex-1)
		}
	}
}

// rangeLess orders ranges by Package, File, StartLine.
func rangeLess(a, b duplicates.Range) bool {
	if a.Package != b.Package {
		return a.Package < b.Package
	}
	if a.File != b.File {
		return a.File < b.File
	}
	return a.StartLine < b.StartLine
}

// groupLess orders groups by Statements descending, then by their first range.
func groupLess(a, b duplicates.Group) bool {
	if a.Statements != b.Statements {
		return a.Statements > b.Statements
	}
	if len(a.Ranges) == 0 || len(b.Ranges) == 0 {
		return false
	}
	return rangeLess(a.Ranges[0], b.Ranges[0])
}

// find runs Find on a fresh copy of fixture name and fails on error.
func find(t *testing.T, name string, opts duplicates.Options) (string, []duplicates.Group) {
	t.Helper()
	root := copyFixture(t, name)
	groups, err := duplicates.Find(t.Context(), root, opts)
	if err != nil {
		t.Fatalf("Find(%s): %v", name, err)
	}
	return root, groups
}
