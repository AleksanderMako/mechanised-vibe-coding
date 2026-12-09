package main_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The signature fixture: module example.com/clisignature, calc.Scale(a, b int) uses both, calc.Trim ignores b; app calls both.
const (
	scaleSymbol = "example.com/clisignature/calc.Scale"
	trimSymbol  = "example.com/clisignature/calc.Trim"
)

// signatureFiles are the fixture files every change rewrites, relative and sorted.
var signatureFiles = []string{"app/app.go", "calc/calc.go"}

// signatureTree reads every fixture file so a failed run can be checked for no change.
func signatureTree(t *testing.T, module string) map[string]string {
	t.Helper()
	contents := map[string]string{}
	for _, relative := range signatureFiles {
		contents[relative] = readFile(t, module, relative)
	}
	return contents
}

// expectSignatureUnchanged checks no fixture file changed.
func expectSignatureUnchanged(t *testing.T, module string, before map[string]string) {
	t.Helper()
	for relative, content := range before {
		if readFile(t, module, relative) != content {
			t.Errorf("%s changed although the run failed:\n%s", relative, readFile(t, module, relative))
		}
	}
}

// signatureWritten is the expected written list: absolute and sorted.
func signatureWritten(module string) []string {
	var paths []string
	for _, relative := range signatureFiles {
		paths = append(paths, filepath.Join(module, filepath.FromSlash(relative)))
	}
	return paths
}

// expectFileContains checks each fragment occurs in module/relative, ignoring whitespace differences.
func expectFileContains(t *testing.T, module, relative string, fragments ...string) {
	t.Helper()
	content := strings.Join(strings.Fields(readFile(t, module, relative)), " ")
	for _, fragment := range fragments {
		if !strings.Contains(content, strings.Join(strings.Fields(fragment), " ")) {
			t.Errorf("%s: want it to contain %q, got:\n%s", relative, fragment, readFile(t, module, relative))
		}
	}
}

// Rules 14 and 15: -add appends by default and the written files are printed one per line.
func TestRefactorSignatureAdd(t *testing.T) {
	module := copyFixture(t, "signature")

	result := runMVC(t, module, "refactor", "signature", "-root", module, "-add", "flag:bool=true", scaleSymbol)

	expectExit(t, result, 0)
	if got, want := nonEmptyLines(result.stdout), signatureWritten(module); !slices.Equal(got, want) {
		t.Errorf("stdout: want %q, got %q\n%s", want, got, result.describe())
	}
	expectFileContains(t, module, "calc/calc.go", "func Scale(a, b int, flag bool) int {", "return Scale(1, 2, true) + Trim(3, 4)")
	expectFileContains(t, module, "app/app.go", "return calc.Scale(5, 6, true) + calc.Trim(7, 8)")
	runGo(t, module, "vet", "./...")
}

// Rule 14: DEFAULT is everything after the first =, so it may contain =; -at sets the index. Stage 4 rule 2 gofmts the written default.
func TestRefactorSignatureAddDefaultWithEqualsAt(t *testing.T) {
	module := copyFixture(t, "signature")

	result := runMVC(t, module, "refactor", "signature", "-root", module, "-add", "same:bool=1==2", "-at", "0", scaleSymbol)

	expectExit(t, result, 0)
	if got, want := nonEmptyLines(result.stdout), signatureWritten(module); !slices.Equal(got, want) {
		t.Errorf("stdout: want %q, got %q\n%s", want, got, result.describe())
	}
	expectFileContains(t, module, "calc/calc.go", "func Scale(same bool, a, b int) int {", "return Scale(1 == 2, 1, 2) + Trim(3, 4)")
	expectFileContains(t, module, "app/app.go", "return calc.Scale(1 == 2, 5, 6) + calc.Trim(7, 8)")
	runGo(t, module, "build", "./...")
}

// Rules 14 and 15: -remove drops the parameter and its arguments; -json prints a JSON array of the written files.
func TestRefactorSignatureRemoveJSON(t *testing.T) {
	module := copyFixture(t, "signature")

	result := runMVC(t, module, "refactor", "signature", "-root", module, "-json", "-remove", "b", trimSymbol)

	expectExit(t, result, 0)
	var written []string
	decodeJSON(t, result, &written)
	if want := signatureWritten(module); !slices.Equal(written, want) {
		t.Errorf("written: want %q, got %q", want, written)
	}
	expectFileContains(t, module, "calc/calc.go", "func Trim(a int) int {", "return Scale(1, 2) + Trim(3)")
	expectFileContains(t, module, "app/app.go", "return calc.Scale(5, 6) + calc.Trim(7)")
	runGo(t, module, "vet", "./...")
}

// Rule 15: -remove without -json prints the written files one per line.
func TestRefactorSignatureRemove(t *testing.T) {
	module := copyFixture(t, "signature")

	result := runMVC(t, module, "refactor", "signature", "-root", module, "-remove", "b", trimSymbol)

	expectExit(t, result, 0)
	if got, want := nonEmptyLines(result.stdout), signatureWritten(module); !slices.Equal(got, want) {
		t.Errorf("stdout: want %q, got %q\n%s", want, got, result.describe())
	}
}

// Rule 14: both or neither flag, a malformed -add, -at with -remove and a wrong argument count are usage errors.
func TestRefactorSignatureUsageErrors(t *testing.T) {
	module := copyFixture(t, "signature")
	before := signatureTree(t, module)
	cases := map[string][]string{
		"both -add and -remove":    {"-add", "flag:bool=true", "-remove", "b", scaleSymbol},
		"neither -add nor -remove": {scaleSymbol},
		"-add without colon":       {"-add", "flagbool=true", scaleSymbol},
		"-add without equals":      {"-add", "flag:bool", scaleSymbol},
		"-at with -remove":         {"-remove", "b", "-at", "1", trimSymbol},
		"no symbol":                {"-add", "flag:bool=true"},
		"two symbols":              {"-remove", "b", trimSymbol, scaleSymbol},
	}
	for name, extra := range cases {
		t.Run(name, func(t *testing.T) {
			args := append([]string{"refactor", "signature", "-root", module}, extra...)
			expectUsageError(t, runMVC(t, module, args...))
		})
	}
	expectSignatureUnchanged(t, module, before)
}

// Rule 15: errors from the refactoring exit 2 with one mvc: line and change nothing.
func TestRefactorSignatureErrors(t *testing.T) {
	cases := []struct {
		name string
		args func(module string) []string
	}{
		{"missing symbol", func(module string) []string {
			return []string{"refactor", "signature", "-root", module, "-remove", "b", "example.com/clisignature/calc.Missing"}
		}},
		{"used parameter", func(module string) []string {
			return []string{"refactor", "signature", "-root", module, "-remove", "a", trimSymbol}
		}},
		{"existing parameter name", func(module string) []string {
			return []string{"refactor", "signature", "-root", module, "-add", "a:int=0", scaleSymbol}
		}},
		{"root without go.mod", func(string) []string {
			return []string{"refactor", "signature", "-root", emptyDir(t), "-remove", "b", trimSymbol}
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			module := copyFixture(t, "signature")
			before := signatureTree(t, module)

			result := runMVC(t, module, test.args(module)...)

			expectOrdinaryError(t, result)
			if lines := nonEmptyLines(result.stderr); len(lines) != 1 {
				t.Errorf("want one stderr line, got %d:\n%s", len(lines), result.describe())
			}
			expectSignatureUnchanged(t, module, before)
		})
	}
}

// The action help names -add and -remove.
func TestRefactorSignatureHelpMentionsFlags(t *testing.T) {
	result := runMVC(t, realTempDir(t), "refactor", "signature", "-h")
	expectExit(t, result, 0)
	for _, flagName := range []string{"-add", "-remove"} {
		if !strings.Contains(result.stdout, flagName) {
			t.Errorf("signature help does not mention %s:\n%s", flagName, result.describe())
		}
	}
}
