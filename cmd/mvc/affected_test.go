package main_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AleksanderMako/mechanised-vibe-coding/verify"
)

// Import paths of the affected fixture's packages, as the text output prints them.
const (
	affectedCalc  = "example.com/affected/calc"
	affectedExtra = "example.com/affected/extra"
)

// committedAffected copies testdata/affected into a temp dir and commits it.
func committedAffected(t *testing.T) string {
	t.Helper()
	root := copyFixture(t, "affected")
	runGit(t, root, "init", "-q")
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "--no-verify", "-m", "fixture")
	return root
}

// replaceOnce swaps the single occurrence of old for replacement in root/relative.
func replaceOnce(t *testing.T, root, relative, old, replacement string) {
	t.Helper()
	content := readFile(t, root, relative)
	if count := strings.Count(content, old); count != 1 {
		t.Fatalf("%s: want exactly one %q, found %d", relative, old, count)
	}
	writeFile(t, root, relative, strings.Replace(content, old, replacement, 1))
}

// changeAddAndDouble edits Add and Double so tests keep passing, and deletes extra/old.go.
func changeAddAndDouble(t *testing.T, root string) {
	t.Helper()
	replaceOnce(t, root, "calc/calc.go", "return a + b", "return b + a")
	replaceOnce(t, root, "calc/calc.go", "return Add(x, x)", "return Add(x, x) + 0")
	if err := os.Remove(filepath.Join(root, "extra", "old.go")); err != nil {
		t.Fatal(err)
	}
}

// affectedLines is the rule 8 output for changeAddAndDouble, before any tests line.
func affectedLines() []string {
	add, double := affectedCalc+".Add", affectedCalc+".Double"
	return []string{
		"changed\t" + add,
		"changed\t" + double,
		"deleted\t" + affectedExtra + ".Old",
		"test\t./calc\tTestAdd\t" + add,
		"test\t./calc\tTestDouble\t" + add + "," + double,
		"test\t./calc\tTestGrow\t" + add,
		"test\t./text\tTestTwice\t" + add + "," + double,
	}
}

// Rules 8 and 9: without -run the changed, deleted and test lines print, no tests line, exit 0.
func TestVerifyAffectedText(t *testing.T) {
	root := committedAffected(t)
	changeAddAndDouble(t, root)
	result := runMVC(t, root, "verify", "affected", "-root", root)
	expectExit(t, result, 0)
	if got, want := nonEmptyLines(result.stdout), affectedLines(); !slices.Equal(got, want) {
		t.Errorf("lines:\n got %q\nwant %q\n%s", got, want, result.describe())
	}
}

// Rules 8 and 9: without -run a change that would break tests still exits 0.
func TestVerifyAffectedWithoutRunNeverFails(t *testing.T) {
	root := committedAffected(t)
	replaceOnce(t, root, "calc/calc.go", "return a + b", "return a - b")
	result := runMVC(t, root, "verify", "affected", "-root", root)
	expectExit(t, result, 0)
	for _, line := range nonEmptyLines(result.stdout) {
		if strings.HasPrefix(line, "tests\t") {
			t.Errorf("tests line printed without -run:\n%s", result.describe())
		}
	}
}

// Rules 8 and 9: with -run and passing tests a final tests<TAB>OK<TAB>N line follows, exit 0.
func TestVerifyAffectedRunPasses(t *testing.T) {
	root := committedAffected(t)
	changeAddAndDouble(t, root)
	result := runMVC(t, root, "verify", "affected", "-root", root, "-run")
	expectExit(t, result, 0)
	want := append(affectedLines(), "tests\tOK\t4")
	if got := nonEmptyLines(result.stdout); !slices.Equal(got, want) {
		t.Errorf("lines:\n got %q\nwant %q\n%s", got, want, result.describe())
	}
}

// Rules 8 and 9: with -run and a failing test, tests<TAB>FAIL<TAB>N then the go test output, exit 1.
func TestVerifyAffectedRunFails(t *testing.T) {
	root := committedAffected(t)
	replaceOnce(t, root, "calc/calc.go", "return a + b", "return a - b")
	result := runMVC(t, root, "verify", "affected", "-root", root, "-run")
	expectExit(t, result, 1)
	add := affectedCalc + ".Add"
	want := []string{
		"changed\t" + add,
		"test\t./calc\tTestAdd\t" + add,
		"test\t./calc\tTestDouble\t" + add,
		"test\t./calc\tTestGrow\t" + add,
		"test\t./text\tTestTwice\t" + add,
		"tests\tFAIL\t4",
	}
	lines := nonEmptyLines(result.stdout)
	if len(lines) <= len(want) || !slices.Equal(lines[:len(want)], want) {
		t.Fatalf("want the lines %q followed by go test output:\n%s", want, result.describe())
	}
	if after := strings.Join(lines[len(want):], "\n"); !strings.Contains(after, "TestAdd") {
		t.Errorf("go test output naming TestAdd does not follow the tests line:\n%s", result.describe())
	}
}

// Rule 9: -json prints the verify.AffectedReport, and a failed -run still exits 1.
func TestVerifyAffectedJSON(t *testing.T) {
	root := committedAffected(t)
	changeAddAndDouble(t, root)
	result := runMVC(t, root, "verify", "affected", "-root", root, "-json")
	expectExit(t, result, 0)
	var report verify.AffectedReport
	decodeJSON(t, result, &report)
	if len(report.Changed) != 3 || len(report.Tests) != 4 || report.Ran || !report.OK {
		t.Errorf("report = %+v, want 3 changed, 4 tests, not ran, OK", report)
	}
	if len(report.Changed) == 3 && (report.Changed[2].Name != "Old" || !report.Changed[2].Deleted) {
		t.Errorf("third changed = %+v, want the deleted Old", report.Changed[2])
	}

	replaceOnce(t, root, "calc/calc.go", "return b + a", "return a - b")
	failed := runMVC(t, root, "verify", "affected", "-root", root, "-run", "-json")
	expectExit(t, failed, 1)
	var failedReport verify.AffectedReport
	decodeJSON(t, failed, &failedReport)
	if !failedReport.Ran || failedReport.OK || strings.TrimSpace(failedReport.Output) == "" {
		t.Errorf("failed run report = %+v, want Ran, not OK, with Output", failedReport)
	}
}

// -base compares against an earlier commit; without it the committed tree is clean.
func TestVerifyAffectedBase(t *testing.T) {
	root := committedAffected(t)
	base := runGit(t, root, "rev-parse", "HEAD")
	replaceOnce(t, root, "calc/calc.go", "const Limit = 10", "const Limit = 12")
	runGit(t, root, "commit", "-q", "--no-verify", "-am", "raise limit")

	withBase := runMVC(t, root, "verify", "affected", "-root", root, "-base", base)
	expectExit(t, withBase, 0)
	want := []string{
		"changed\t" + affectedCalc + ".Limit",
		"test\t./calc\tTestLimit\t" + affectedCalc + ".Limit",
	}
	if got := nonEmptyLines(withBase.stdout); !slices.Equal(got, want) {
		t.Errorf("with -base:\n got %q\nwant %q\n%s", got, want, withBase.describe())
	}

	clean := runMVC(t, root, "verify", "affected", "-root", root)
	expectExit(t, clean, 0)
	if strings.TrimSpace(clean.stdout) != "" {
		t.Errorf("clean tree against HEAD must print nothing:\n%s", clean.describe())
	}
}

// -pkg restricts which packages contribute tests.
func TestVerifyAffectedPkg(t *testing.T) {
	root := committedAffected(t)
	replaceOnce(t, root, "calc/calc.go", "return a + b", "return b + a")
	result := runMVC(t, root, "verify", "affected", "-root", root, "-pkg", "./calc")
	expectExit(t, result, 0)
	for _, line := range nonEmptyLines(result.stdout) {
		if strings.HasPrefix(line, "test\t") && !strings.HasPrefix(line, "test\t./calc\t") {
			t.Errorf("test line outside -pkg ./calc: %q\n%s", line, result.describe())
		}
	}
	if !strings.Contains(result.stdout, "test\t./calc\tTestAdd\t") {
		t.Errorf("TestAdd missing:\n%s", result.describe())
	}
}

// Rule 1 through the CLI: setup problems are ordinary errors, and an unknown base is named.
func TestVerifyAffectedErrors(t *testing.T) {
	expectOrdinaryError(t, runMVC(t, emptyDir(t), "verify", "affected", "-root", emptyDir(t)))

	root := committedAffected(t)
	const base = "no-such-revision-affected"
	result := runMVC(t, root, "verify", "affected", "-root", root, "-base", base)
	expectOrdinaryError(t, result)
	if !strings.Contains(result.stderr, base) {
		t.Errorf("stderr does not name the base %q:\n%s", base, result.describe())
	}
}

// Rule 10: the help says reachability is static and does not follow interface dispatch.
func TestVerifyAffectedHelpExplainsStaticReachability(t *testing.T) {
	result := runMVC(t, realTempDir(t), "verify", "affected", "-h")
	expectExit(t, result, 0)
	help := strings.ToLower(result.stdout)
	for _, want := range []string{"static", "interface"} {
		if !strings.Contains(help, want) {
			t.Errorf("affected help does not mention %q:\n%s", want, result.describe())
		}
	}
}
