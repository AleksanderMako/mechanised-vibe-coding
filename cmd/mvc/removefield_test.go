package main_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AleksanderMako/mechanised-vibe-coding/refactor"
)

// The remove-field fixture: module example.com/cliremovefield with shop.Order, whose Note is only written and Secret is read.
const (
	removeFieldFile = "shop/shop.go"
	noteField       = "example.com/cliremovefield/shop.Order.Note"
	secretField     = "example.com/cliremovefield/shop.Order.Secret"
)

// planLine renders rule 11's FILE:LINE:COL<TAB>ACTION<TAB>REASON<TAB>CONTEXT for the use on a marker line; needle starts at the column.
func planLine(t *testing.T, module, marker, needle, action, reason string) string {
	t.Helper()
	found, text := 0, ""
	for index, line := range strings.Split(readFile(t, module, removeFieldFile), "\n") {
		if strings.HasSuffix(strings.TrimRight(line, " \t\r"), "// rf:"+marker) {
			if found != 0 {
				t.Fatalf("marker %q appears twice", marker)
			}
			found, text = index+1, line
		}
	}
	if found == 0 {
		t.Fatalf("marker %q not found in %s", marker, removeFieldFile)
	}
	column := strings.Index(text, needle)
	if column < 0 {
		t.Fatalf("needle %q not on the line of marker %q", needle, marker)
	}
	file := filepath.Join(module, filepath.FromSlash(removeFieldFile))
	return fmt.Sprintf("%s:%d:%d\t%s\t%s\t%s", file, found, column+1, action, reason, strings.TrimSpace(text))
}

// notePlan are the plan lines for Order.Note, in file order.
func notePlan(t *testing.T, module string) []string {
	t.Helper()
	return []string{
		planLine(t, module, "note-decl", "Note", "delete-field", ""),
		planLine(t, module, "literal", "Note:", "delete-element", ""),
		planLine(t, module, "note-statement", "Note", "delete-statement", ""),
	}
}

// secretKeptLine is the plan line of the one read of Order.Secret.
func secretKeptLine(t *testing.T, module string) string {
	t.Helper()
	return planLine(t, module, "secret-read", "Secret", "keep", "read")
}

// outputLines splits stdout into lines without the final newline, keeping empty columns intact.
func outputLines(stdout string) []string {
	trimmed := strings.TrimRight(stdout, "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

// Rule 11: -plan prints one line per use with an empty REASON for deletions, exit 0 when nothing is kept, and writes nothing.
func TestRefactorRemoveFieldPlanWithoutKeptUses(t *testing.T) {
	module := copyFixture(t, "removefield")
	before := readFile(t, module, removeFieldFile)

	result := runMVC(t, module, "refactor", "remove-field", "-root", module, "-plan", noteField)

	expectExit(t, result, 0)
	if got, want := outputLines(result.stdout), notePlan(t, module); !slices.Equal(got, want) {
		t.Errorf("plan lines:\nwant %q\ngot  %q\n%s", want, got, result.describe())
	}
	if readFile(t, module, removeFieldFile) != before {
		t.Error("-plan changed the file")
	}
}

// Rule 11: -plan exits 1 when a use is kept and lists it with ACTION keep and REASON read.
func TestRefactorRemoveFieldPlanWithKeptUse(t *testing.T) {
	module := copyFixture(t, "removefield")
	before := readFile(t, module, removeFieldFile)

	result := runMVC(t, module, "refactor", "remove-field", "-root", module, "-plan", secretField)

	expectExit(t, result, 1)
	want := []string{
		planLine(t, module, "secret-decl", "Secret", "delete-field", ""),
		planLine(t, module, "literal", "Secret:", "delete-element", ""),
		secretKeptLine(t, module),
	}
	if got := outputLines(result.stdout); !slices.Equal(got, want) {
		t.Errorf("plan lines:\nwant %q\ngot  %q\n%s", want, got, result.describe())
	}
	if readFile(t, module, removeFieldFile) != before {
		t.Error("-plan changed the file")
	}
}

// Rule 11: -plan -json prints the refactor.FieldRemoval with Written nil.
func TestRefactorRemoveFieldPlanJSON(t *testing.T) {
	module := copyFixture(t, "removefield")

	result := runMVC(t, module, "refactor", "remove-field", "-root", module, "-plan", "-json", noteField)

	expectExit(t, result, 0)
	var plan refactor.FieldRemoval
	decodeJSON(t, result, &plan)
	if plan.Written != nil {
		t.Errorf("Written: want nil for a plan, got %v", plan.Written)
	}
	var actions []string
	for _, use := range plan.Uses {
		actions = append(actions, use.Action)
		if use.File != filepath.Join(module, filepath.FromSlash(removeFieldFile)) {
			t.Errorf("use in an unexpected file: %+v", use)
		}
	}
	if want := []string{"delete-field", "delete-element", "delete-statement"}; !slices.Equal(actions, want) {
		t.Errorf("actions: want %q, got %q", want, actions)
	}
}

// Rule 12: without -plan a removal prints the written files and exits 0.
func TestRefactorRemoveFieldSuccess(t *testing.T) {
	module := copyFixture(t, "removefield")

	result := runMVC(t, module, "refactor", "remove-field", "-root", module, noteField)

	expectExit(t, result, 0)
	want := []string{filepath.Join(module, "shop", "shop.go")}
	if got := nonEmptyLines(result.stdout); !slices.Equal(got, want) {
		t.Errorf("stdout: want %q, got %q\n%s", want, got, result.describe())
	}
	content := readFile(t, module, removeFieldFile)
	// The declaration line, the literal element and the statement go; prose elsewhere may still say Note.
	for _, gone := range []string{"Note   string", "rf:note-decl", `Note: "new"`, "order.Note", "rf:note-statement", `"annotated"`} {
		if strings.Contains(content, gone) {
			t.Errorf("file still contains %q:\n%s", gone, content)
		}
	}
	runGo(t, module, "vet", "./...")
}

// Rule 12: with -json a removal prints the refactor.FieldRemoval with Written filled.
func TestRefactorRemoveFieldSuccessJSON(t *testing.T) {
	module := copyFixture(t, "removefield")

	result := runMVC(t, module, "refactor", "remove-field", "-root", module, "-json", noteField)

	expectExit(t, result, 0)
	var removal refactor.FieldRemoval
	decodeJSON(t, result, &removal)
	if want := []string{filepath.Join(module, "shop", "shop.go")}; !slices.Equal(removal.Written, want) {
		t.Errorf("Written: want %q, got %q", want, removal.Written)
	}
	if len(removal.Kept()) != 0 {
		t.Errorf("successful removal reports kept uses: %+v", removal.Kept())
	}
}

// Rule 12: a kept use prints the kept lines on stdout, the error on stderr as mvc: ..., exit 1, and writes nothing.
func TestRefactorRemoveFieldKeptUse(t *testing.T) {
	module := copyFixture(t, "removefield")
	before := readFile(t, module, removeFieldFile)

	result := runMVC(t, module, "refactor", "remove-field", "-root", module, secretField)

	expectExit(t, result, 1)
	if got, want := outputLines(result.stdout), []string{secretKeptLine(t, module)}; !slices.Equal(got, want) {
		t.Errorf("stdout: want %q, got %q\n%s", want, got, result.describe())
	}
	if !strings.HasPrefix(result.stderr, "mvc: ") {
		t.Errorf("stderr does not start with %q:\n%s", "mvc: ", result.describe())
	}
	if readFile(t, module, removeFieldFile) != before {
		t.Error("file changed although a use is kept")
	}
}

// Rule 12: other errors exit 2 as the other refactor actions do.
func TestRefactorRemoveFieldOtherErrors(t *testing.T) {
	cases := []struct {
		name string
		args func(module string) []string
	}{
		{"missing field", func(module string) []string {
			return []string{"refactor", "remove-field", "-root", module, "example.com/cliremovefield/shop.Order.Missing"}
		}},
		{"function instead of field", func(module string) []string {
			return []string{"refactor", "remove-field", "-root", module, "example.com/cliremovefield/shop.New"}
		}},
		{"root without go.mod", func(string) []string {
			return []string{"refactor", "remove-field", "-root", emptyDir(t), noteField}
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			module := copyFixture(t, "removefield")
			before := readFile(t, module, removeFieldFile)

			result := runMVC(t, module, test.args(module)...)

			expectOrdinaryError(t, result)
			if readFile(t, module, removeFieldFile) != before {
				t.Error("file changed despite the error")
			}
		})
	}
}

// Rule 10: exactly one TYPE.FIELD argument; anything else is a usage error.
func TestRefactorRemoveFieldArgumentCount(t *testing.T) {
	module := copyFixture(t, "removefield")
	before := readFile(t, module, removeFieldFile)
	for name, extra := range map[string][]string{
		"no argument":         nil,
		"two arguments":       {noteField, secretField},
		"plan without symbol": {"-plan"},
	} {
		t.Run(name, func(t *testing.T) {
			args := append([]string{"refactor", "remove-field", "-root", module}, extra...)
			expectUsageError(t, runMVC(t, module, args...))
		})
	}
	if readFile(t, module, removeFieldFile) != before {
		t.Error("file changed despite the usage errors")
	}
}

// The action help names -plan.
func TestRefactorRemoveFieldHelpMentionsPlan(t *testing.T) {
	result := runMVC(t, realTempDir(t), "refactor", "remove-field", "-h")
	expectExit(t, result, 0)
	if !strings.Contains(result.stdout, "-plan") {
		t.Errorf("remove-field help does not mention -plan:\n%s", result.describe())
	}
}
