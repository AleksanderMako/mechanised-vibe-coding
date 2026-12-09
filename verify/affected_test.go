package verify_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AleksanderMako/mechanised-vibe-coding/verify"
)

// affectedModule is the import path of testdata/affected.
const affectedModule = "example.com/affected"

// calcPath and friends name the fixture's packages by import path.
const (
	calcPath  = affectedModule + "/calc"
	textPath  = affectedModule + "/text"
	extraPath = affectedModule + "/extra"
)

// committedAffected copies the affected fixture into a temp dir and commits it.
func committedAffected(t *testing.T) string {
	t.Helper()
	root := copyFixture(t, "affected")
	commitAll(t, root)
	return root
}

// replaceInFile swaps the single occurrence of old for replacement in root/relative.
func replaceInFile(t *testing.T, root, relative, old, replacement string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(string(content), old); count != 1 {
		t.Fatalf("%s: want exactly one %q, found %d", relative, old, count)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(content), old, replacement, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// gitOutput runs git in dir and returns its trimmed stdout.
func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = dir
	output, err := command.Output()
	if err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(output))
}

// affected runs verify.Affected and fails the test on an error.
func affected(t *testing.T, opts verify.AffectedOptions) verify.AffectedReport {
	t.Helper()
	report, err := verify.Affected(context.Background(), opts)
	if err != nil {
		t.Fatalf("Affected(%+v): %v", opts, err)
	}
	return report
}

// changedDecl builds the expected Changed entry for a working tree file.
func changedDecl(root, importPath, name, relative string) verify.Changed {
	return verify.Changed{Package: importPath, Name: name, File: filepath.Join(root, filepath.FromSlash(relative))}
}

// affectedTest builds the expected AffectedTest entry.
func affectedTest(root, dir, name, relative string, reaches ...string) verify.AffectedTest {
	return verify.AffectedTest{Package: dir, Name: name, File: filepath.Join(root, filepath.FromSlash(relative)), Reaches: reaches}
}

// assertChanged compares the Changed list exactly, order included.
func assertChanged(t *testing.T, report verify.AffectedReport, want ...verify.Changed) {
	t.Helper()
	if want == nil {
		want = []verify.Changed{}
	}
	if !slices.Equal(report.Changed, want) {
		t.Errorf("Changed:\n got %+v\nwant %+v", report.Changed, want)
	}
}

// assertTests compares the Tests list exactly, order and Reaches included.
func assertTests(t *testing.T, report verify.AffectedReport, want ...verify.AffectedTest) {
	t.Helper()
	equal := len(report.Tests) == len(want)
	for index := 0; equal && index < len(want); index++ {
		got, expected := report.Tests[index], want[index]
		equal = got.Package == expected.Package && got.Name == expected.Name &&
			got.File == expected.File && slices.Equal(got.Reaches, expected.Reaches)
	}
	if !equal {
		t.Errorf("Tests:\n got %+v\nwant %+v", report.Tests, want)
	}
}

// assertNotRun checks the run fields of a report computed without running anything.
func assertNotRun(t *testing.T, report verify.AffectedReport) {
	t.Helper()
	if report.Ran || !report.OK || report.Output != "" {
		t.Errorf("want Ran false, OK true, Output empty; got Ran=%v OK=%v Output=%q", report.Ran, report.OK, report.Output)
	}
}

// Definitions and rule 4: a changed function is listed and exactly the tests reaching it,
// directly, through a function, through a method or across packages, are listed.
func TestAffected_ChangedFunctionListsTestsThatReachIt(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/calc.go", "return a + b", "return b + a")
	report := affected(t, verify.AffectedOptions{Root: root})
	assertChanged(t, report, changedDecl(root, calcPath, "Add", "calc/calc.go"))
	add := calcPath + ".Add"
	assertTests(t, report,
		affectedTest(root, "./calc", "TestAdd", "calc/calc_test.go", add),
		affectedTest(root, "./calc", "TestDouble", "calc/calc_test.go", add),
		affectedTest(root, "./calc", "TestGrow", "calc/calc_test.go", add),
		affectedTest(root, "./text", "TestTwice", "text/text_test.go", add),
	)
	assertNotRun(t, report)
}

// Definitions: Reaches lists every changed declaration a test reaches, sorted.
func TestAffected_ReachesIsSorted(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/calc.go", "return a + b", "return b + a")
	replaceInFile(t, root, "calc/calc.go", "return Add(x, x)", "return Add(x, x) + 0")
	report := affected(t, verify.AffectedOptions{Root: root})
	assertChanged(t, report,
		changedDecl(root, calcPath, "Add", "calc/calc.go"),
		changedDecl(root, calcPath, "Double", "calc/calc.go"),
	)
	add, double := calcPath+".Add", calcPath+".Double"
	assertTests(t, report,
		affectedTest(root, "./calc", "TestAdd", "calc/calc_test.go", add),
		affectedTest(root, "./calc", "TestDouble", "calc/calc_test.go", add, double),
		affectedTest(root, "./calc", "TestGrow", "calc/calc_test.go", add),
		affectedTest(root, "./text", "TestTwice", "text/text_test.go", add, double),
	)
}

// Definitions: a method is named Type.Method with the pointer receiver stripped.
func TestAffected_PointerMethodIsNamedTypeDotMethod(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/calc.go", "b.N = Add(b.N, 1)", "b.N = Add(1, b.N)")
	report := affected(t, verify.AffectedOptions{Root: root})
	assertChanged(t, report, changedDecl(root, calcPath, "Box.Grow", "calc/calc.go"))
	assertTests(t, report, affectedTest(root, "./calc", "TestGrow", "calc/calc_test.go", calcPath+".Box.Grow"))
}

// Definitions: a method on a generic type is named Type.Method with type parameters stripped.
func TestAffected_GenericMethodIsNamedWithoutTypeParameters(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/calc.go", "s.items = append(s.items, v)", "s.items = append(s.items[:len(s.items):len(s.items)], v)")
	report := affected(t, verify.AffectedOptions{Root: root})
	assertChanged(t, report, changedDecl(root, calcPath, "Stack.Push", "calc/calc.go"))
	assertTests(t, report, affectedTest(root, "./calc", "TestStack", "calc/calc_test.go", calcPath+".Stack.Push"))
}

// Definitions: a changed constant is a changed declaration and tests referencing it reach it.
func TestAffected_ChangedConstant(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/calc.go", "const Limit = 10", "const Limit = 11")
	report := affected(t, verify.AffectedOptions{Root: root})
	assertChanged(t, report, changedDecl(root, calcPath, "Limit", "calc/calc.go"))
	assertTests(t, report, affectedTest(root, "./calc", "TestLimit", "calc/calc_test.go", calcPath+".Limit"))
}

// Definitions: a changed variable is reached directly and through a function that reads it.
func TestAffected_ChangedVariable(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/calc.go", "var Scale = 2", "var Scale = 3")
	report := affected(t, verify.AffectedOptions{Root: root})
	assertChanged(t, report, changedDecl(root, calcPath, "Scale", "calc/calc.go"))
	assertTests(t, report, affectedTest(root, "./calc", "TestScaled", "calc/calc_test.go", calcPath+".Scale"))
}

// Definitions: a changed type declaration is listed by its name.
func TestAffected_ChangedType(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/calc.go", "\tN int\n", "\tN    int\n\tName string\n")
	report := affected(t, verify.AffectedOptions{Root: root})
	assertChanged(t, report, changedDecl(root, calcPath, "Box", "calc/calc.go"))
	assertTests(t, report, affectedTest(root, "./calc", "TestGrow", "calc/calc_test.go", calcPath+".Box"))
}

// Definitions: a change to the doc comment alone is not a change.
func TestAffected_DocCommentOnlyIsNotAChange(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/calc.go", "// Add returns the sum of a and b.", "// Add adds a and b.\n// It is commutative.")
	replaceInFile(t, root, "calc/calc.go", "// Limit is a fixed upper bound.", "// Limit bounds things.")
	report := affected(t, verify.AffectedOptions{Root: root})
	if len(report.Changed) != 0 || len(report.Tests) != 0 {
		t.Errorf("doc comment edit: want nothing changed, got Changed=%+v Tests=%+v", report.Changed, report.Tests)
	}
}

// Rule 2: whitespace go/printer normalises away inside a body is not a change.
func TestAffected_WhitespaceOnlyIsNotAChange(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/calc.go", "\treturn a + b\n", "\t\t  return   a  +   b   \n")
	report := affected(t, verify.AffectedOptions{Root: root})
	if len(report.Changed) != 0 || len(report.Tests) != 0 {
		t.Errorf("whitespace edit: want nothing changed, got Changed=%+v Tests=%+v", report.Changed, report.Tests)
	}
}

// Definitions and rule 4: a new file counts every declaration, and a new test reaches itself.
func TestAffected_NewFileCountsEveryDeclaration(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	writeFile(t, root, "calc/triple.go", "package calc\n\n// Three is three.\nconst Three = 3\n\n// Triple returns three times x.\nfunc Triple(x int) int {\n\treturn x * Three\n}\n")
	writeFile(t, root, "calc/triple_test.go", "package calc\n\nimport \"testing\"\n\nfunc TestTriple(t *testing.T) {\n\tif Triple(2) != 6 {\n\t\tt.Fatal(\"Triple(2) != 6\")\n\t}\n}\n")
	report := affected(t, verify.AffectedOptions{Root: root})
	assertChanged(t, report,
		changedDecl(root, calcPath, "TestTriple", "calc/triple_test.go"),
		changedDecl(root, calcPath, "Three", "calc/triple.go"),
		changedDecl(root, calcPath, "Triple", "calc/triple.go"),
	)
	assertTests(t, report, affectedTest(root, "./calc", "TestTriple", "calc/triple_test.go",
		calcPath+".TestTriple", calcPath+".Three", calcPath+".Triple"))
}

// Definitions: a deleted file reports its declarations as deleted, at the base path, and affects no test.
func TestAffected_DeletedFileReportsDeletionsAndAffectsNoTest(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	removePath(t, root, "extra/old.go")
	report := affected(t, verify.AffectedOptions{Root: root})
	want := changedDecl(root, extraPath, "Old", "extra/old.go")
	want.Deleted = true
	assertChanged(t, report, want)
	assertTests(t, report)
}

// Rule 4: a test function whose own body changed reaches itself.
func TestAffected_ChangedTestReachesItself(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/calc_test.go", `len("abc") != 3`, `len("abcd") != 4`)
	report := affected(t, verify.AffectedOptions{Root: root})
	assertChanged(t, report, changedDecl(root, calcPath, "TestNothing", "calc/calc_test.go"))
	assertTests(t, report, affectedTest(root, "./calc", "TestNothing", "calc/calc_test.go", calcPath+".TestNothing"))
}

// Definitions: a method reached only through an interface method call is not followed.
func TestAffected_InterfaceDispatchIsNotFollowed(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/shape.go", "return s.Side * s.Side", "return s.Side * s.Side * 1")
	report := affected(t, verify.AffectedOptions{Root: root})
	assertChanged(t, report, changedDecl(root, calcPath, "Square.Area", "calc/shape.go"))
	// TestArea calls the method directly; TestMeasure only reaches it through Shape.Area.
	assertTests(t, report, affectedTest(root, "./calc", "TestArea", "calc/calc_test.go", calcPath+".Square.Area"))
}

// Definition of base: staged, unstaged and untracked changes all count against HEAD.
func TestAffected_StagedUnstagedAndUntrackedCount(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "text/text.go", `+ "!"`, `+ "!!"[:1]`)
	runGit(t, root, "add", "text/text.go")
	replaceInFile(t, root, "calc/calc.go", "return 7", "return 8")
	writeFile(t, root, "extra/fresh.go", "package extra\n\n// Fresh is untracked.\nfunc Fresh() int {\n\treturn 3\n}\n")
	report := affected(t, verify.AffectedOptions{Root: root})
	assertChanged(t, report,
		changedDecl(root, calcPath, "Unused", "calc/calc.go"),
		changedDecl(root, extraPath, "Fresh", "extra/fresh.go"),
		changedDecl(root, textPath, "Shout", "text/text.go"),
	)
	assertTests(t, report, affectedTest(root, "./text", "TestShout", "text/text_test.go", textPath+".Shout"))
}

// Definition of base: changes committed after Base count; against HEAD the same tree is clean.
func TestAffected_CommittedChangesAfterBaseCount(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	base := gitOutput(t, root, "rev-parse", "HEAD")
	replaceInFile(t, root, "calc/calc.go", "const Limit = 10", "const Limit = 12")
	runGit(t, root, "commit", "-q", "--no-verify", "-am", "raise limit")

	for _, revision := range []string{base, "HEAD~1"} {
		report := affected(t, verify.AffectedOptions{Root: root, Base: revision})
		assertChanged(t, report, changedDecl(root, calcPath, "Limit", "calc/calc.go"))
		assertTests(t, report, affectedTest(root, "./calc", "TestLimit", "calc/calc_test.go", calcPath+".Limit"))
	}

	report := affected(t, verify.AffectedOptions{Root: root})
	if len(report.Changed) != 0 || len(report.Tests) != 0 {
		t.Errorf("against HEAD: want nothing, got Changed=%+v Tests=%+v", report.Changed, report.Tests)
	}
}

// Rule 3: packages outside Patterns cannot contribute tests.
func TestAffected_PatternsRestrictWhichPackagesContributeTests(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/calc.go", "return a + b", "return b + a")
	report := affected(t, verify.AffectedOptions{Root: root, Patterns: []string{"./calc"}})
	add := calcPath + ".Add"
	assertTests(t, report,
		affectedTest(root, "./calc", "TestAdd", "calc/calc_test.go", add),
		affectedTest(root, "./calc", "TestDouble", "calc/calc_test.go", add),
		affectedTest(root, "./calc", "TestGrow", "calc/calc_test.go", add),
	)
}

// Rule 3: a package that does not type check is an ordinary error.
func TestAffected_BrokenPackageIsAnError(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "text/text.go", `return strings.ToUpper(s) + "!"`, `return strings.ToUpper(s) + missingName`)
	if _, err := verify.Affected(context.Background(), verify.AffectedOptions{Root: root}); err == nil {
		t.Error("broken package: want an error, got nil")
	}
}

// Rule 5: running passing affected tests gives Ran true, OK true and no Output.
func TestAffected_RunPassingTests(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/calc.go", "return a + b", "return b + a")
	report := affected(t, verify.AffectedOptions{Root: root, Run: true})
	if len(report.Tests) == 0 {
		t.Fatal("want affected tests, got none")
	}
	if !report.Ran || !report.OK || report.Output != "" {
		t.Errorf("want Ran true, OK true, Output empty; got Ran=%v OK=%v Output:\n%s", report.Ran, report.OK, report.Output)
	}
}

// Rule 5: a change that breaks a reaching test gives Ran true, OK false and the go test output.
func TestAffected_RunFailingTest(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/calc.go", "return a + b", "return a - b")
	report := affected(t, verify.AffectedOptions{Root: root, Run: true})
	if !report.Ran || report.OK {
		t.Errorf("want Ran true, OK false; got Ran=%v OK=%v", report.Ran, report.OK)
	}
	if strings.TrimSpace(report.Output) == "" || !strings.Contains(report.Output, "TestAdd") {
		t.Errorf("Output must hold the go test output naming TestAdd, got:\n%s", report.Output)
	}
}

// Rule 5: Run with no affected test runs nothing and is OK.
func TestAffected_RunWithNoAffectedTest(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/calc.go", "return 7", "return 8")
	report := affected(t, verify.AffectedOptions{Root: root, Run: true})
	assertChanged(t, report, changedDecl(root, calcPath, "Unused", "calc/calc.go"))
	assertTests(t, report)
	assertNotRun(t, report)
}

// Rule 6: without Run nothing runs, even when a reaching test would fail.
func TestAffected_WithoutRunNothingRuns(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	replaceInFile(t, root, "calc/calc.go", "return a + b", "return a - b")
	report := affected(t, verify.AffectedOptions{Root: root})
	if len(report.Tests) == 0 {
		t.Fatal("want affected tests, got none")
	}
	assertNotRun(t, report)
}

// Rule 7: a clean tree gives empty, non nil Changed and Tests.
func TestAffected_CleanTreeGivesEmptyNonNilLists(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	report := affected(t, verify.AffectedOptions{Root: root, Run: true})
	if report.Changed == nil || len(report.Changed) != 0 {
		t.Errorf("Changed: want empty non nil, got %#v", report.Changed)
	}
	if report.Tests == nil || len(report.Tests) != 0 {
		t.Errorf("Tests: want empty non nil, got %#v", report.Tests)
	}
	assertNotRun(t, report)
}

// Rule 1: setup problems are ordinary errors.
func TestAffected_SetupErrors(t *testing.T) {
	t.Parallel()
	withoutModule, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, withoutModule, "a.go", "package a\n")
	commitAll(t, withoutModule)
	outsideGit := copyFixture(t, "affected")

	cases := []struct {
		name string
		root string
	}{
		{name: "empty root", root: ""},
		{name: "root without go.mod", root: withoutModule},
		{name: "root outside a git work tree", root: outsideGit},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := verify.Affected(context.Background(), verify.AffectedOptions{Root: testCase.root}); err == nil {
				t.Error("want an error, got nil")
			}
		})
	}
}

// Rule 1: a Base git cannot resolve is an ordinary error naming it.
func TestAffected_UnresolvableBaseIsAnErrorNamingIt(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	const base = "no-such-revision-affected"
	_, err := verify.Affected(context.Background(), verify.AffectedOptions{Root: root, Base: base})
	if err == nil {
		t.Fatal("unresolvable base: want an error, got nil")
	}
	if !strings.Contains(err.Error(), base) {
		t.Errorf("error %q does not name the base %q", err, base)
	}
}

// Rule 2: a working tree file that does not parse is an ordinary error naming it.
func TestAffected_UnparsableFileIsAnErrorNamingIt(t *testing.T) {
	t.Parallel()
	root := committedAffected(t)
	writeFile(t, root, "calc/broken.go", "package calc\n\nfunc Broken( {\n")
	_, err := verify.Affected(context.Background(), verify.AffectedOptions{Root: root})
	if err == nil {
		t.Fatal("unparsable file: want an error, got nil")
	}
	if !strings.Contains(err.Error(), "broken.go") {
		t.Errorf("error %q does not name broken.go", err)
	}
}
