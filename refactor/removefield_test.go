package refactor_test

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/AleksanderMako/mechanised-vibe-coding/editset"
	"github.com/AleksanderMako/mechanised-vibe-coding/refactor"
	"github.com/AleksanderMako/mechanised-vibe-coding/symbols"
)

// removeFieldFixture is the fixture module of the remove-field tests, module example.com/removefield.
const (
	removeFieldFixture = "removefield"
	removeFieldModule  = "example.com/removefield"
)

// Actions and reasons the contract names.
const (
	actionDeleteField     = "delete-field"
	actionDeleteElement   = "delete-element"
	actionDeleteStatement = "delete-statement"
	actionKeep            = "keep"
	reasonRead            = "read"
	reasonImpure          = "impure"
	reasonMulti           = "multi"
)

// The fixture files the Order field removals rewrite.
var orderChangedFiles = []string{"cart/cart.go", "shop/external_test.go", "shop/shop.go", "shop/shop_test.go"}

// rfSymbol builds a Symbol in the remove-field fixture module.
func rfSymbol(packageDir, name string) symbols.Symbol {
	return symbols.Symbol{Package: removeFieldModule + "/" + packageDir, Name: name}
}

// rfMarkerLine returns the 1-based line of root/relative ending with "// rf:<marker>", and that line.
func rfMarkerLine(t *testing.T, root, relative, marker string) (int, string) {
	t.Helper()
	found, text := 0, ""
	for index, line := range strings.Split(readFile(t, root, relative), "\n") {
		if strings.HasSuffix(strings.TrimRight(line, " \t\r"), "// rf:"+marker) {
			if found != 0 {
				t.Fatalf("marker %q appears twice in %s", marker, relative)
			}
			found, text = index+1, line
		}
	}
	if found == 0 {
		t.Fatalf("marker %q not found in %s", marker, relative)
	}
	return found, text
}

// expectedUse describes one use by its marker line; needle is the text that starts at the use's column.
type expectedUse struct {
	file          string // slash path relative to the fixture root
	packageSuffix string // "_test" for an external test package
	marker        string
	needle        string
	action        string
	reason        string
}

// build turns the description into the FieldUse the contract promises.
func (want expectedUse) build(t *testing.T, root string, field symbols.Symbol) refactor.FieldUse {
	t.Helper()
	line, text := rfMarkerLine(t, root, want.file, want.marker)
	index := strings.Index(text, want.needle)
	if index < 0 {
		t.Fatalf("needle %q not on the line of marker %q: %q", want.needle, want.marker, text)
	}
	return refactor.FieldUse{
		Reference: symbols.Reference{
			Package:   removeFieldModule + "/" + filepath.ToSlash(filepath.Dir(want.file)) + want.packageSuffix,
			File:      filepath.Join(root, filepath.FromSlash(want.file)),
			Line:      line,
			Column:    index + 1,
			Kind:      symbols.KindValue,
			Test:      strings.HasSuffix(want.file, "_test.go"),
			Context:   strings.TrimSpace(text),
			Generated: filepath.Base(want.file) == "zz_generated.go",
			Symbol:    field,
		},
		Action: want.action,
		Reason: want.reason,
	}
}

// compareUses orders uses by Package, File, Line, Column as rule 2 promises.
func compareUses(a, b refactor.FieldUse) int {
	return cmp.Or(
		cmp.Compare(a.Package, b.Package),
		cmp.Compare(a.File, b.File),
		cmp.Compare(a.Line, b.Line),
		cmp.Compare(a.Column, b.Column),
	)
}

// scoreField is the field whose uses cover every action and reason.
var scoreField = rfSymbol("model", "Record.Score")

// scoreUses are every use of model.Record.Score in the fixture.
var scoreUses = []expectedUse{
	{"model/model.go", "", "decl", "Score", actionDeleteField, ""},
	{"model/model.go", "", "keyed-pure", "Score", actionDeleteElement, ""},
	{"model/model.go", "", "keyed-impure", "Score", actionKeep, reasonImpure},
	{"model/model.go", "", "unkeyed", "2, 3}", actionDeleteElement, ""},
	{"model/model.go", "", "assign", "Score", actionDeleteStatement, ""},
	{"model/model.go", "", "add-assign", "Score", actionDeleteStatement, ""},
	{"model/model.go", "", "inc", "Score", actionDeleteStatement, ""},
	{"model/model.go", "", "conversion", "Score", actionDeleteStatement, ""},
	{"model/model.go", "", "assign-impure", "Score", actionKeep, reasonImpure},
	{"model/model.go", "", "multi", "Score", actionKeep, reasonMulti},
	{"model/model.go", "", "impure-target", "Score", actionKeep, reasonImpure},
	{"model/model.go", "", "read-expr", "Score", actionKeep, reasonRead},
	{"model/model.go", "", "read-arg", "Score", actionKeep, reasonRead},
	{"model/model.go", "", "read-pointer", "Score", actionKeep, reasonRead},
	{"model/model_test.go", "", "test-assign", "Score", actionDeleteStatement, ""},
	{"model/zz_generated.go", "", "generated", "Score", actionDeleteElement, ""},
	{"model/external_test.go", "_test", "external-read", "Score", actionKeep, reasonRead},
	{"report/report.go", "", "promoted", "Score", actionKeep, reasonRead},
	{"report/report.go", "", "other-package", "Score", actionDeleteStatement, ""},
	{"report/report.go", "", "other-literal", "Score", actionDeleteElement, ""},
}

// expectedScorePlan builds the sorted plan for scoreField in root.
func expectedScorePlan(t *testing.T, root string) []refactor.FieldUse {
	t.Helper()
	var uses []refactor.FieldUse
	for _, want := range scoreUses {
		uses = append(uses, want.build(t, root, scoreField))
	}
	slices.SortStableFunc(uses, compareUses)
	return uses
}

// assertUses compares the uses one by one so a failure names the differing use.
func assertUses(t *testing.T, got, want []refactor.FieldUse) {
	t.Helper()
	for index := range max(len(got), len(want)) {
		switch {
		case index >= len(got):
			t.Errorf("missing use %d: want %+v", index, want[index])
		case index >= len(want):
			t.Errorf("unexpected use %d: got %+v", index, got[index])
		case got[index] != want[index]:
			t.Errorf("use %d:\nwant %+v\ngot  %+v", index, want[index], got[index])
		}
	}
}

// keptMessages renders kept uses as FILE:LINE:COL (REASON) joined by "; ", with FILE absolute or relative to root.
func keptMessages(t *testing.T, root string, kept []refactor.FieldUse) (absolute, relative string) {
	t.Helper()
	var absoluteParts, relativeParts []string
	for _, use := range kept {
		relativeFile, err := filepath.Rel(root, use.File)
		if err != nil {
			t.Fatal(err)
		}
		suffix := ":" + strconv.Itoa(use.Line) + ":" + strconv.Itoa(use.Column) + " (" + use.Reason + ")"
		absoluteParts = append(absoluteParts, use.File+suffix)
		relativeParts = append(relativeParts, relativeFile+suffix)
	}
	return strings.Join(absoluteParts, "; "), strings.Join(relativeParts, "; ")
}

// mustRemoveField runs RemoveField on a fresh copy and fails the test on an error.
func mustRemoveField(t *testing.T, root string, field symbols.Symbol, opts refactor.Options) refactor.FieldRemoval {
	t.Helper()
	removal, err := refactor.RemoveField(context.Background(), root, field, opts)
	if err != nil {
		t.Fatalf("RemoveField %s: %v", field, err)
	}
	return removal
}

// assertRemovedOutcome checks what every successful removal promises: no kept use, the declaration listed, Written right, the module builds.
func assertRemovedOutcome(t *testing.T, root string, before tree, removal refactor.FieldRemoval, wantChanged []string) {
	t.Helper()
	if kept := removal.Kept(); len(kept) != 0 {
		t.Errorf("successful removal reports kept uses: %+v", kept)
	}
	declarations := 0
	for _, use := range removal.Uses {
		if use.Action == actionDeleteField {
			declarations++
		}
	}
	if declarations != 1 {
		t.Errorf("want exactly one delete-field use in Uses, got %d: %+v", declarations, removal.Uses)
	}
	assertWritten(t, root, before, removal.Written, wantChanged, nil)
	for _, relative := range wantChanged {
		parseFile(t, root, relative)
	}
	assertModuleBuilds(t, root)
}

// Rule 2 and the definitions: the plan lists the declaration and every use, each with its action and reason, sorted.
func TestPlanRemoveFieldListsEveryUseWithItsAction(t *testing.T) {
	root := copyFixture(t, removeFieldFixture)
	before := readTree(t, root)

	plan, err := refactor.PlanRemoveField(context.Background(), root, scoreField, refactor.Options{})
	if err != nil {
		t.Fatalf("PlanRemoveField: %v", err)
	}

	assertUses(t, plan.Uses, expectedScorePlan(t, root))
	if plan.Written != nil {
		t.Errorf("a plan has Written nil, got %v", plan.Written)
	}
	assertTreeUnchanged(t, root, before)
}

// Rule 2: sorting is by Package, File, Line, Column and the declaration comes first in its file.
func TestPlanRemoveFieldIsSortedWithDeclarationFirstInItsFile(t *testing.T) {
	root := copyFixture(t, removeFieldFixture)

	plan, err := refactor.PlanRemoveField(context.Background(), root, scoreField, refactor.Options{})
	if err != nil {
		t.Fatalf("PlanRemoveField: %v", err)
	}

	if !slices.IsSortedFunc(plan.Uses, compareUses) {
		t.Errorf("uses are not sorted by Package, File, Line, Column: %+v", plan.Uses)
	}
	declarationFile := filepath.Join(root, "model", "model.go")
	for _, use := range plan.Uses {
		if use.File != declarationFile {
			continue
		}
		if use.Action != actionDeleteField {
			t.Errorf("first use in %s: want the delete-field declaration, got %+v", declarationFile, use)
		}
		break
	}
}

// Kept reports exactly the keep uses, in plan order.
func TestPlanRemoveFieldKept(t *testing.T) {
	root := copyFixture(t, removeFieldFixture)

	plan, err := refactor.PlanRemoveField(context.Background(), root, scoreField, refactor.Options{})
	if err != nil {
		t.Fatalf("PlanRemoveField: %v", err)
	}

	var want []refactor.FieldUse
	for _, use := range expectedScorePlan(t, root) {
		if use.Action == actionKeep {
			want = append(want, use)
		}
	}
	assertUses(t, plan.Kept(), want)
}

// Rule 2: a field with only deletable uses has no kept use, and test and other package uses are listed.
func TestPlanRemoveFieldWithOnlyDeletableUses(t *testing.T) {
	root := copyFixture(t, removeFieldFixture)

	plan, err := refactor.PlanRemoveField(context.Background(), root, rfSymbol("shop", "Order.Note"), refactor.Options{})
	if err != nil {
		t.Fatalf("PlanRemoveField: %v", err)
	}

	if kept := plan.Kept(); len(kept) != 0 {
		t.Errorf("want no kept use, got %+v", kept)
	}
	seenFiles := map[string]bool{}
	for _, use := range plan.Uses {
		relative, err := filepath.Rel(root, use.File)
		if err != nil {
			t.Fatal(err)
		}
		seenFiles[filepath.ToSlash(relative)] = true
	}
	for _, relative := range orderChangedFiles {
		if !seenFiles[relative] {
			t.Errorf("no use listed in %s: %+v", relative, plan.Uses)
		}
	}
	// The elided literal in shop_test.go and the indexed target are writes too.
	testNote, _ := rfMarkerLine(t, root, "shop/shop_test.go", "test-note")
	found := false
	for _, use := range plan.Uses {
		if use.File == filepath.Join(root, "shop", "shop_test.go") && use.Line == testNote {
			found = true
			if use.Action != actionDeleteStatement || !use.Test {
				t.Errorf("test file statement: want delete-statement with Test true, got %+v", use)
			}
		}
	}
	if !found {
		t.Errorf("the statement in shop_test.go is missing: %+v", plan.Uses)
	}
}

// Rules 3, 4 and 5 and 7: a field with only writes is removed with its comments, every literal stays well formed, and the module builds.
func TestRemoveFieldDeletesDeclarationElementsAndStatements(t *testing.T) {
	root := copyFixture(t, removeFieldFixture)
	before := readTree(t, root)

	removal := mustRemoveField(t, root, rfSymbol("shop", "Order.Note"), refactor.Options{})

	assertRemovedOutcome(t, root, before, removal, orderChangedFiles)
	for _, relative := range orderChangedFiles {
		if count := identifierCount(t, root, relative, "Note"); count != 0 {
			t.Errorf("%s still has %d Note identifiers:\n%s", relative, count, readFile(t, root, relative))
		}
	}
	// Rule 3: doc comment and line comment go with the declaration.
	assertNotContains(t, root, "shop/shop.go", "Note is free text nobody reads.", "rf:note-decl")
	assertContains(t, root, "shop/shop.go", "Legacy, Count int", "Total int")
	// Rule 4: keyed single line literals in every position, unkeyed single and multi line literals.
	assertContains(t, root, "shop/shop.go",
		"last := Order{ID: 1}",
		"first := Order{ID: 2}",
		"middle := Order{ID: 3, Total: 4}",
		"unkeyed := Order{9, 10, 11, 12}",
		"multi := Order{ ID: 13, Legacy: 14, Count: 15, }",
		"spread := Order{ 16, 17, 18, 19, }",
	)
	assertNotContains(t, root, "shop/shop.go", `"last"`, `"first"`, `"middle"`, `"unkeyed"`, `"multi"`, `"spread"`)
	// Rule 5: statements and their line comments go; an emptied block stays.
	assertNotContains(t, root, "shop/shop.go", `"statement"`, `"!"`, `"indexed"`, `"only"`, "rf:note-statement", "rf:only")
	assertContains(t, root, "shop/shop.go", "if flag { }", "order.Legacy++", "order.Legacy = 20", "order.Total = order.Count + order.ID")
	assertNotContains(t, root, "shop/shop_test.go", `"test"`, `"elided"`, "rf:test-note")
	assertContains(t, root, "shop/shop_test.go", "[]Order{{ID: 1}}", "order.Legacy = 1")
	assertContains(t, root, "shop/external_test.go", "shop.Order{ID: 1}", "order.Legacy = 2")
	assertContains(t, root, "cart/cart.go", "shop.Order{ID: order.ID, Legacy: 4}", "order.Legacy = 3")
	assertNotContains(t, root, "cart/cart.go", "order.Note")
}

// Rule 3: a name in a multi-name declaration loses only that name; the unkeyed literals lose the element at its index.
func TestRemoveFieldFromMultiNameDeclaration(t *testing.T) {
	root := copyFixture(t, removeFieldFixture)
	before := readTree(t, root)

	removal := mustRemoveField(t, root, rfSymbol("shop", "Order.Legacy"), refactor.Options{})

	assertRemovedOutcome(t, root, before, removal, orderChangedFiles)
	for _, relative := range orderChangedFiles {
		if count := identifierCount(t, root, relative, "Legacy"); count != 0 {
			t.Errorf("%s still has %d Legacy identifiers:\n%s", relative, count, readFile(t, root, relative))
		}
	}
	assertContains(t, root, "shop/shop.go",
		"Note string // rf:note-decl",
		"Count int",
		"Total int",
		"last := Order{ID: 1, Note: \"last\"}",
		"legacyLast := Order{ID: 5}",
		"legacyFirst := Order{Count: 8}",
		"unkeyed := Order{9, \"unkeyed\", 11, 12}",
		"multi := Order{ ID: 13, Note: \"multi\", Count: 15, }",
		"spread := Order{ 16, \"spread\", 18, 19, }",
		"order.Note = \"statement\" // rf:note-statement",
	)
	assertNotContains(t, root, "shop/shop.go", "rf:legacy-statement", "order.Legacy++")
	assertContains(t, root, "cart/cart.go", "shop.Order{ID: order.ID, Note: label}", "order.Note = label")
}

// Rule 6: a kept use makes RemoveField wrap ErrFieldRead, list each kept use, return the plan and write nothing.
func TestRemoveFieldWithKeptUseWrapsErrFieldRead(t *testing.T) {
	root := copyFixture(t, removeFieldFixture)
	before := readTree(t, root)

	removal, err := refactor.RemoveField(context.Background(), root, scoreField, refactor.Options{})

	assertErrorIs(t, err, refactor.ErrFieldRead)
	assertNotBuildError(t, err)
	assertTreeUnchanged(t, root, before)
	want := expectedScorePlan(t, root)
	assertUses(t, removal.Uses, want)
	if removal.Written != nil {
		t.Errorf("Written: want nil, got %v", removal.Written)
	}
	var kept []refactor.FieldUse
	for _, use := range want {
		if use.Action == actionKeep {
			kept = append(kept, use)
		}
	}
	absolute, relative := keptMessages(t, root, kept)
	if !strings.Contains(err.Error(), absolute) && !strings.Contains(err.Error(), relative) {
		t.Errorf("error must list every kept use as FILE:LINE:COL (REASON) joined by \"; \":\nwant %q\ngot  %q", absolute, err.Error())
	}
}

// Rule 1: a field that does not exist wraps symbols.ErrNotFound.
func TestRemoveFieldMissingWrapsErrNotFound(t *testing.T) {
	for _, field := range []symbols.Symbol{
		rfSymbol("shop", "Order.Missing"),
		rfSymbol("shop", "Nope.Note"),
		rfSymbol("nowhere", "Order.Note"),
	} {
		t.Run(field.String(), func(t *testing.T) {
			root := copyFixture(t, removeFieldFixture)
			before := readTree(t, root)

			_, planErr := refactor.PlanRemoveField(context.Background(), root, field, refactor.Options{})
			_, removeErr := refactor.RemoveField(context.Background(), root, field, refactor.Options{})

			assertErrorIs(t, planErr, symbols.ErrNotFound)
			assertErrorIs(t, removeErr, symbols.ErrNotFound)
			assertTreeUnchanged(t, root, before)
		})
	}
}

// Rule 1: something that exists but is not a removable field wraps ErrUnsupportedUse.
func TestRemoveFieldNotAFieldWrapsErrUnsupportedUse(t *testing.T) {
	cases := []struct {
		name  string
		field symbols.Symbol
	}{
		{"embedded field", rfSymbol("report", "Wrapper.Record")},
		{"method", rfSymbol("shop", "Order.Describe")},
		{"package level variable", rfSymbol("shop", "DefaultName")},
		{"function", rfSymbol("shop", "Single")},
		{"type", rfSymbol("shop", "Order")},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := copyFixture(t, removeFieldFixture)
			before := readTree(t, root)

			_, planErr := refactor.PlanRemoveField(context.Background(), root, test.field, refactor.Options{})
			_, removeErr := refactor.RemoveField(context.Background(), root, test.field, refactor.Options{})

			assertErrorIs(t, planErr, refactor.ErrUnsupportedUse)
			assertErrorIs(t, removeErr, refactor.ErrUnsupportedUse)
			assertNotBuildError(t, removeErr)
			assertTreeUnchanged(t, root, before)
		})
	}
}

// Stage 4 rule 1: a root without go.mod is an ordinary error for both calls.
func TestRemoveFieldRootWithoutGoMod(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "shop/shop.go", "package shop\n\ntype Order struct {\n\tNote string\n}\n")
	before := readTree(t, root)
	field := symbols.Symbol{Package: removeFieldModule + "/shop", Name: "Order.Note"}

	if _, err := refactor.PlanRemoveField(context.Background(), root, field, refactor.Options{}); err == nil {
		t.Error("PlanRemoveField: want an error for a root without go.mod, got nil")
	}
	if _, err := refactor.RemoveField(context.Background(), root, field, refactor.Options{}); err == nil {
		t.Error("RemoveField: want an error for a root without go.mod, got nil")
	}
	assertTreeUnchanged(t, root, before)
}

// Rule 7 and stage 4 rules 2 and 3: a deletion that leaves a variable unused fails the build, restores the files and still lists them.
func TestRemoveFieldBuildFailureRestoresFiles(t *testing.T) {
	root := copyFixture(t, removeFieldFixture)
	before := readTree(t, root)

	removal, err := refactor.RemoveField(context.Background(), root, rfSymbol("leftover", "Box.Size"), refactor.Options{})

	var buildErr *editset.BuildError
	if !errors.As(err, &buildErr) {
		t.Fatalf("want *editset.BuildError, got %T: %v", err, err)
	}
	if errors.Is(err, refactor.ErrFieldRead) {
		t.Errorf("a build failure must not wrap ErrFieldRead: %v", err)
	}
	assertTreeUnchanged(t, root, before)
	if want := absolutePaths(root, []string{"leftover/leftover.go"}); !slices.Equal(removal.Written, want) {
		t.Errorf("Written after a failed build: want %v, got %v", want, removal.Written)
	}
}

// Stage 4 rule 2: NoBuild keeps the result that would not build.
func TestRemoveFieldNoBuildSkipsTheBuild(t *testing.T) {
	root := copyFixture(t, removeFieldFixture)
	before := readTree(t, root)

	removal := mustRemoveField(t, root, rfSymbol("leftover", "Box.Size"), refactor.Options{NoBuild: true})

	assertWritten(t, root, before, removal.Written, []string{"leftover/leftover.go"}, nil)
	if count := identifierCount(t, root, "leftover/leftover.go", "Size"); count != 0 {
		t.Errorf("Size still present:\n%s", readFile(t, root, "leftover/leftover.go"))
	}
	assertContains(t, root, "leftover/leftover.go", "size := 2", `box.Label = "filled"`, "Label string")
	assertNotContains(t, root, "leftover/leftover.go", "rf:leftover")
}

// brokenDependentSource imports shop and has a type error, so it may use the field.
const brokenDependentSource = `package brokenuser

import "example.com/removefield/shop"

// Use writes the field a removal would have to delete.
func Use(order *shop.Order) {
	order.Note = "broken"
}

// Oops has a type error on purpose.
var Oops = undefinedName
`

// Rule 9 and stage 9 rule 8: a broken package that depends on the field's package wraps ErrBrokenPackage.
func TestRemoveFieldBrokenDependentWrapsErrBrokenPackage(t *testing.T) {
	root := copyFixture(t, removeFieldFixture)
	writeFile(t, root, "brokenuser/brokenuser.go", brokenDependentSource)
	before := readTree(t, root)
	field := rfSymbol("shop", "Order.Note")

	_, planErr := refactor.PlanRemoveField(context.Background(), root, field, refactor.Options{})
	_, removeErr := refactor.RemoveField(context.Background(), root, field, refactor.Options{})

	assertErrorIs(t, planErr, refactor.ErrBrokenPackage)
	assertErrorIs(t, removeErr, refactor.ErrBrokenPackage)
	if !strings.Contains(removeErr.Error(), removeFieldModule+"/brokenuser") {
		t.Errorf("error must name the broken package: %v", removeErr)
	}
	assertTreeUnchanged(t, root, before)
}

// Rule 9 and stage 9 rule 9: a broken package that cannot see the field is ignored and logged.
func TestRemoveFieldIgnoresUnrelatedBrokenPackage(t *testing.T) {
	root := copyFixture(t, removeFieldFixture)
	writeFile(t, root, "stale/stale.go", "package stale\n\nvar count int = \"not a number\"\n")
	before := readTree(t, root)
	recorder := &logRecorder{}

	removal := mustRemoveField(t, root, rfSymbol("shop", "Order.Note"), refactor.Options{Logf: recorder.logf})

	assertWritten(t, root, before, removal.Written, orderChangedFiles, nil)
	prefix := "refactor: ignoring package " + removeFieldModule + "/stale: "
	found := 0
	for _, line := range recorder.snapshot() {
		if strings.HasPrefix(line, prefix) {
			found++
		}
	}
	if found != 1 {
		t.Errorf("want one log line starting %q, got %q", prefix, recorder.snapshot())
	}
}

// Stage 9 rule 7: with Strict any broken package is an error and nothing is written.
func TestRemoveFieldStrictFailsOnAnyBrokenPackage(t *testing.T) {
	root := copyFixture(t, removeFieldFixture)
	writeFile(t, root, "stale/stale.go", "package stale\n\nvar count int = \"not a number\"\n")
	before := readTree(t, root)

	_, err := refactor.RemoveField(context.Background(), root, rfSymbol("shop", "Order.Note"), refactor.Options{Strict: true})

	if err == nil {
		t.Fatal("want an error with Strict and a broken package, got nil")
	}
	assertNotBuildError(t, err)
	assertTreeUnchanged(t, root, before)
}
