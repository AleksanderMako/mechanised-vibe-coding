package refactor_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/AleksanderMako/mechanised-vibe-coding/editset"
	"github.com/AleksanderMako/mechanised-vibe-coding/refactor"
	"github.com/AleksanderMako/mechanised-vibe-coding/symbols"
)

// signatureFixture is the fixture module of the change-signature tests, module example.com/signature.
const (
	signatureFixture = "signature"
	signatureModule  = "example.com/signature"
)

// The fixture files each target's call sites live in.
var (
	scaleChangedFiles = []string{"calc/calc.go", "calc/calc_test.go", "calc/external_test.go", "calc/zz_generated.go", "use/use.go"}
	addChangedFiles   = []string{"calc/calc.go", "calc/external_test.go", "deep/deep.go", "use/use.go"}
)

// sigSymbol builds a Symbol in the change-signature fixture module.
func sigSymbol(packageDir, name string) symbols.Symbol {
	return symbols.Symbol{Package: signatureModule + "/" + packageDir, Name: name}
}

// flagParameter is a parameter whose default needs no qualification anywhere.
var flagParameter = refactor.Parameter{Name: "flag", Type: "bool", Default: "true"}

// markedCode returns the code of the line ending in "// rf:<marker>", without that comment, whitespace collapsed.
func markedCode(t *testing.T, root, relative, marker string) string {
	t.Helper()
	_, text := rfMarkerLine(t, root, relative, marker)
	code, _, _ := strings.Cut(text, "// rf:"+marker)
	return normalizeSpace(code)
}

// markedLines maps "file|marker" to the code expected on that marker line after the rewrite.
type markedLines map[[2]string]string

// assertMarkedLines compares each marker line with the expected code, ignoring whitespace differences.
func assertMarkedLines(t *testing.T, root string, want markedLines) {
	t.Helper()
	for key, code := range want {
		if got := markedCode(t, root, key[0], key[1]); got != normalizeSpace(code) {
			t.Errorf("%s rf:%s:\nwant %q\ngot  %q", key[0], key[1], normalizeSpace(code), got)
		}
	}
}

// assertErrorNamesPosition checks err names the marker line as FILE:LINE:COL, the column at one of the needles.
// FILE may be absolute or relative to the root; both end in the slash relative path.
func assertErrorNamesPosition(t *testing.T, err error, root, relative, marker string, needles ...string) {
	t.Helper()
	line, text := rfMarkerLine(t, root, relative, marker)
	var candidates []string
	for _, needle := range needles {
		index := strings.Index(text, needle)
		if index < 0 {
			t.Fatalf("needle %q not on the line of marker %q: %q", needle, marker, text)
		}
		candidates = append(candidates, fmt.Sprintf("%s:%d:%d", relative, line, index+1))
	}
	for _, candidate := range candidates {
		if strings.Contains(err.Error(), candidate) {
			return
		}
	}
	t.Errorf("error must name the use as FILE:LINE:COL, one of %q:\n%v", candidates, err)
}

// assertErrorNamesLine checks err names relative:LINE: of the marker line, the column left open.
func assertErrorNamesLine(t *testing.T, err error, relative string, line int) {
	t.Helper()
	if want := fmt.Sprintf("%s:%d:", relative, line); !strings.Contains(err.Error(), want) {
		t.Errorf("error must name the call site %s..., got:\n%v", want, err)
	}
}

// refactorSentinels are the sentinels an ordinary error must not wrap.
var refactorSentinels = []error{
	refactor.ErrConflict, refactor.ErrUnsupportedUse, refactor.ErrBreaksInterface, refactor.ErrBadName,
	refactor.ErrParameterUsed, refactor.ErrBrokenPackage, symbols.ErrNotFound,
}

// assertOrdinaryError checks err is set, raised before writing, and wraps none of the sentinels.
func assertOrdinaryError(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("want an ordinary error, got nil")
	}
	assertNotBuildError(t, err)
	for _, sentinel := range refactorSentinels {
		if errors.Is(err, sentinel) {
			t.Errorf("want an ordinary error, got one wrapping %q: %v", sentinel, err)
		}
	}
}

// signatureOperation is one AddParameter or RemoveParameter call on a fixture copy.
type signatureOperation struct {
	name string
	run  func(root string, fn symbols.Symbol) ([]string, error)
}

// bothOperations runs AddParameter with a harmless parameter and RemoveParameter of "unused", for rules shared by both.
var bothOperations = []signatureOperation{
	{"AddParameter", func(root string, fn symbols.Symbol) ([]string, error) {
		return refactor.AddParameter(context.Background(), root, fn, refactor.Parameter{Name: "extra", Type: "int", Default: "0"}, -1, refactor.Options{})
	}},
	{"RemoveParameter", func(root string, fn symbols.Symbol) ([]string, error) {
		return refactor.RemoveParameter(context.Background(), root, fn, "unused", refactor.Options{})
	}},
}

// mustAddParameter runs AddParameter on root and fails the test on an error.
func mustAddParameter(t *testing.T, root string, fn symbols.Symbol, param refactor.Parameter, index int) []string {
	t.Helper()
	written, err := refactor.AddParameter(context.Background(), root, fn, param, index, refactor.Options{})
	if err != nil {
		t.Fatalf("AddParameter %s %+v at %d: %v", fn, param, index, err)
	}
	return written
}

// mustRemoveParameter runs RemoveParameter on root and fails the test on an error.
func mustRemoveParameter(t *testing.T, root string, fn symbols.Symbol, name string) []string {
	t.Helper()
	written, err := refactor.RemoveParameter(context.Background(), root, fn, name, refactor.Options{})
	if err != nil {
		t.Fatalf("RemoveParameter %s %q: %v", fn, name, err)
	}
	return written
}

// assertSignatureOutcome checks what every success promises: Written is exactly the changed files and the module builds and vets.
func assertSignatureOutcome(t *testing.T, root string, before tree, written, wantChanged []string) {
	t.Helper()
	assertWritten(t, root, before, written, wantChanged, nil)
	for _, relative := range wantChanged {
		parseFile(t, root, relative)
	}
	assertModuleBuilds(t, root)
}

// Rules 4, 8 and 9: the parameter goes in its own group at index, the grouped a, b int stays or is split,
// and every call site in the package, its tests, the generated file and another package gets the default there.
func TestAddParameterAtEveryIndexOfAGroupedList(t *testing.T) {
	cases := []struct {
		name  string
		index int
		decl  string
		calls markedLines
	}{
		{"append with -1", -1, "func Scale(a, b int, flag bool) int {", markedLines{
			{"calc/calc.go", "scale-local"}:             "return Scale(2, 3, true)",
			{"calc/calc_test.go", "scale-test"}:         "if Scale(7, 8, true) != 56 {",
			{"calc/external_test.go", "scale-external"}: "if calc.Scale(1, 1, true) != 1 {",
			{"calc/zz_generated.go", "scale-generated"}: "return Scale(5, 6, true)",
			{"use/use.go", "scale-other"}:               "total := calc.Scale(4, 5, true)",
		}},
		{"append with len", 2, "func Scale(a, b int, flag bool) int {", markedLines{
			{"calc/calc.go", "scale-local"}:             "return Scale(2, 3, true)",
			{"calc/calc_test.go", "scale-test"}:         "if Scale(7, 8, true) != 56 {",
			{"calc/external_test.go", "scale-external"}: "if calc.Scale(1, 1, true) != 1 {",
			{"calc/zz_generated.go", "scale-generated"}: "return Scale(5, 6, true)",
			{"use/use.go", "scale-other"}:               "total := calc.Scale(4, 5, true)",
		}},
		{"insert at 0", 0, "func Scale(flag bool, a, b int) int {", markedLines{
			{"calc/calc.go", "scale-local"}:             "return Scale(true, 2, 3)",
			{"calc/calc_test.go", "scale-test"}:         "if Scale(true, 7, 8) != 56 {",
			{"calc/external_test.go", "scale-external"}: "if calc.Scale(true, 1, 1) != 1 {",
			{"calc/zz_generated.go", "scale-generated"}: "return Scale(true, 5, 6)",
			{"use/use.go", "scale-other"}:               "total := calc.Scale(true, 4, 5)",
		}},
		{"insert in the middle of the group", 1, "func Scale(a int, flag bool, b int) int {", markedLines{
			{"calc/calc.go", "scale-local"}:             "return Scale(2, true, 3)",
			{"calc/calc_test.go", "scale-test"}:         "if Scale(7, true, 8) != 56 {",
			{"calc/external_test.go", "scale-external"}: "if calc.Scale(1, true, 1) != 1 {",
			{"calc/zz_generated.go", "scale-generated"}: "return Scale(5, true, 6)",
			{"use/use.go", "scale-other"}:               "total := calc.Scale(4, true, 5)",
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := copyFixture(t, signatureFixture)
			before := readTree(t, root)

			written := mustAddParameter(t, root, sigSymbol("calc", "Scale"), flagParameter, test.index)

			assertSignatureOutcome(t, root, before, written, scaleChangedFiles)
			assertContains(t, root, "calc/calc.go", test.decl)
			assertMarkedLines(t, root, test.calls)
		})
	}
}

// Rules 4, 7 and 8: a method gains a parameter; method calls, a directly called method expression and calls through
// an embedded field are rewritten; Limit is qualified outside calc and calc is imported where it was missing.
func TestAddParameterToMethodQualifiesDefaultInOtherPackages(t *testing.T) {
	root := copyFixture(t, signatureFixture)
	before := readTree(t, root)

	written := mustAddParameter(t, root, sigSymbol("calc", "Counter.Add"), refactor.Parameter{Name: "scale", Type: "int", Default: "Limit"}, -1)

	assertSignatureOutcome(t, root, before, written, addChangedFiles)
	assertContains(t, root, "calc/calc.go", "func (c *Counter) Add(n int, scale int) int {")
	assertMarkedLines(t, root, markedLines{
		{"calc/calc.go", "add-local"}:             "return c.Add(c.total, Limit)",
		{"calc/external_test.go", "add-external"}: "if counter.Add(9, calc.Limit) != 9 {",
		{"use/use.go", "add-method"}:              "total += counter.Add(1, calc.Limit)",
		{"use/use.go", "add-expr"}:                "total += (*calc.Counter).Add(counter, 2, calc.Limit)",
		{"use/use.go", "add-embedded"}:            "total += wrapper.Add(3, calc.Limit)",
		{"deep/deep.go", "add-deep"}:              "return wrapper.Add(5, calc.Limit)",
	})
	assertContains(t, root, "deep/deep.go", `"example.com/signature/calc"`)
}

// Rules 8 and 9: appending to a variadic function puts the parameter before the variadic one,
// and every call, a spread xs... included, gets the default before the variadic arguments.
func TestAddParameterToVariadicFunction(t *testing.T) {
	root := copyFixture(t, signatureFixture)
	before := readTree(t, root)

	written := mustAddParameter(t, root, sigSymbol("calc", "Sum"), refactor.Parameter{Name: "label", Type: "string", Default: `"sum"`}, -1)

	assertSignatureOutcome(t, root, before, written, []string{"calc/calc.go", "use/use.go"})
	assertContains(t, root, "calc/calc.go", "func Sum(base int, label string, xs ...int) int {")
	assertMarkedLines(t, root, markedLines{
		{"use/use.go", "sum-spread"}: `total += calc.Sum(1, "sum", xs...)`,
		{"use/use.go", "sum-list"}:   `total += calc.Sum(1, "sum", 2, 3)`,
		{"use/use.go", "sum-none"}:   `total += calc.Sum(1, "sum")`,
	})
}

// Rule 7: a default naming an imported package gets that package's import name in each call site's file,
// an alias where the file has one, and the import is added where it is missing.
func TestAddParameterDefaultNamingAnImportedPackage(t *testing.T) {
	root := copyFixture(t, signatureFixture)
	before := readTree(t, root)

	written := mustAddParameter(t, root, sigSymbol("calc", "Delay"), refactor.Parameter{Name: "pad", Type: "time.Duration", Default: "time.Second"}, -1)

	assertSignatureOutcome(t, root, before, written, []string{"calc/calc.go", "use/clock.go", "use/use.go"})
	assertContains(t, root, "calc/calc.go", "func Delay(d time.Duration, pad time.Duration) time.Duration {")
	assertMarkedLines(t, root, markedLines{
		{"calc/calc.go", "delay-local"}: "return Delay(time.Millisecond, time.Second)",
		{"use/clock.go", "delay-alias"}: "return calc.Delay(stdtime.Minute, stdtime.Second)",
		{"use/use.go", "delay-plain"}:   "total += int(calc.Delay(0, time.Second))",
	})
	assertContains(t, root, "use/use.go", `"time"`)
}

// Rule 7: an unexported default is written verbatim when every call site is in the function's package.
func TestAddParameterUnexportedDefaultInsideItsPackage(t *testing.T) {
	root := copyFixture(t, signatureFixture)
	before := readTree(t, root)

	written := mustAddParameter(t, root, sigSymbol("calc", "Local"), refactor.Parameter{Name: "bound", Type: "int", Default: "threshold"}, -1)

	assertSignatureOutcome(t, root, before, written, []string{"calc/calc.go"})
	assertContains(t, root, "calc/calc.go", "func Local(n int, bound int) int {")
	assertMarkedLines(t, root, markedLines{{"calc/calc.go", "local-call"}: "return Local(4, threshold)"})
}

// Rule 7: an unexported default cannot be named at a call site in another package.
func TestAddParameterUnexportedDefaultInOtherPackageWrapsErrUnsupportedUse(t *testing.T) {
	root := copyFixture(t, signatureFixture)
	before := readTree(t, root)

	_, err := refactor.AddParameter(context.Background(), root, sigSymbol("calc", "Counter.Add"),
		refactor.Parameter{Name: "bound", Type: "int", Default: "threshold"}, -1, refactor.Options{})

	assertErrorIs(t, err, refactor.ErrUnsupportedUse)
	assertNotBuildError(t, err)
	assertTreeUnchanged(t, root, before)
}

// Rule 5: a package level name the body does not reference is no conflict.
func TestAddParameterNamedLikeAnUnreferencedPackageDeclaration(t *testing.T) {
	root := copyFixture(t, signatureFixture)
	before := readTree(t, root)

	written := mustAddParameter(t, root, sigSymbol("calc", "Scale"), refactor.Parameter{Name: "Limit", Type: "bool", Default: "false"}, -1)

	assertSignatureOutcome(t, root, before, written, scaleChangedFiles)
	assertContains(t, root, "calc/calc.go", "func Scale(a, b int, Limit bool) int {")
}

// Rule 5: an invalid identifier or a keyword wraps ErrBadName.
func TestAddParameterBadNameWrapsErrBadName(t *testing.T) {
	for _, name := range []string{"", "1x", "func", "range", "a-b", "two words"} {
		t.Run(name, func(t *testing.T) {
			root := copyFixture(t, signatureFixture)
			before := readTree(t, root)

			_, err := refactor.AddParameter(context.Background(), root, sigSymbol("calc", "Scale"),
				refactor.Parameter{Name: name, Type: "bool", Default: "true"}, -1, refactor.Options{})

			assertErrorIs(t, err, refactor.ErrBadName)
			assertNotBuildError(t, err)
			assertTreeUnchanged(t, root, before)
		})
	}
}

// Rule 5: an existing parameter, a named result, or a package level declaration the body references wraps ErrConflict.
func TestAddParameterConflictWrapsErrConflict(t *testing.T) {
	cases := []struct {
		name  string
		fn    symbols.Symbol
		param string
	}{
		{"existing parameter", sigSymbol("calc", "Scale"), "b"},
		{"existing method parameter", sigSymbol("calc", "Counter.Add"), "n"},
		{"named result", sigSymbol("calc", "Named"), "out"},
		{"package level name used in the body", sigSymbol("calc", "Bounded"), "Limit"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := copyFixture(t, signatureFixture)
			before := readTree(t, root)

			_, err := refactor.AddParameter(context.Background(), root, test.fn,
				refactor.Parameter{Name: test.param, Type: "int", Default: "0"}, -1, refactor.Options{})

			assertErrorIs(t, err, refactor.ErrConflict)
			assertNotBuildError(t, err)
			assertTreeUnchanged(t, root, before)
		})
	}
}

// Rules 6, 7 and 8: a type or default that does not parse, a non-type, an empty default and an index out of range are ordinary errors.
func TestAddParameterInvalidInputIsAnOrdinaryError(t *testing.T) {
	cases := []struct {
		name  string
		param refactor.Parameter
		index int
	}{
		{"type does not parse", refactor.Parameter{Name: "flag", Type: "int)", Default: "0"}, -1},
		{"type is empty brackets", refactor.Parameter{Name: "flag", Type: "[]", Default: "nil"}, -1},
		{"type is not a type form", refactor.Parameter{Name: "flag", Type: "1 + 2", Default: "0"}, -1},
		{"default does not parse", refactor.Parameter{Name: "flag", Type: "int", Default: "1 +"}, -1},
		{"default is two statements", refactor.Parameter{Name: "flag", Type: "int", Default: "x := 1"}, -1},
		{"default is empty", refactor.Parameter{Name: "flag", Type: "int", Default: ""}, -1},
		{"index beyond len", flagParameter, 3},
		{"index below -1", flagParameter, -2},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := copyFixture(t, signatureFixture)
			before := readTree(t, root)

			_, err := refactor.AddParameter(context.Background(), root, sigSymbol("calc", "Scale"), test.param, test.index, refactor.Options{})

			assertOrdinaryError(t, err)
			assertTreeUnchanged(t, root, before)
		})
	}
}

// Rule 2: a value use, or a call whose only argument is a multi value call, wraps ErrUnsupportedUse and names FILE:LINE:COL.
func TestSignatureValueUseWrapsErrUnsupportedUse(t *testing.T) {
	cases := []struct {
		name    string
		fn      symbols.Symbol
		marker  string
		needles []string
	}{
		{"function passed as a value", sigSymbol("values", "Passed"), "passed-value", []string{"Passed"}},
		{"function assigned to a variable", sigSymbol("values", "Assigned"), "assigned-value", []string{"Assigned"}},
		{"method value", sigSymbol("values", "Box.Fetch"), "method-value", []string{"Box{}.Fetch", "Fetch"}},
		{"method expression not called", sigSymbol("values", "Box.Put"), "method-expression", []string{"Box.Put", "Put"}},
		{"multi value argument", sigSymbol("values", "Both"), "multi", []string{"Both(", "Pair()"}},
	}
	for _, test := range cases {
		for _, op := range bothOperations {
			t.Run(test.name+"/"+op.name, func(t *testing.T) {
				root := copyFixture(t, signatureFixture)
				before := readTree(t, root)

				_, err := op.run(root, test.fn)

				assertErrorIs(t, err, refactor.ErrUnsupportedUse)
				assertNotBuildError(t, err)
				assertErrorNamesPosition(t, err, root, "values/values.go", test.marker, test.needles...)
				assertTreeUnchanged(t, root, before)
			})
		}
	}
}

// Rule 3: a method implementing an interface that is used as a type wraps ErrBreaksInterface.
func TestSignatureInterfaceImplementationWrapsErrBreaksInterface(t *testing.T) {
	for _, op := range bothOperations {
		t.Run(op.name, func(t *testing.T) {
			root := copyFixture(t, signatureFixture)
			before := readTree(t, root)

			_, err := op.run(root, sigSymbol("values", "Impl.Get"))

			assertErrorIs(t, err, refactor.ErrBreaksInterface)
			assertNotBuildError(t, err)
			assertTreeUnchanged(t, root, before)
		})
	}
}

// Rule 1: a function literal variable, an interface method, a generic function, a method of a generic type
// and a type wrap ErrUnsupportedUse.
func TestSignatureUnsupportedTargetWrapsErrUnsupportedUse(t *testing.T) {
	cases := []struct {
		name string
		fn   symbols.Symbol
	}{
		{"function literal variable", sigSymbol("values", "Hook")},
		{"interface method", sigSymbol("values", "Getter.Get")},
		{"generic function", sigSymbol("values", "Map")},
		{"method of a generic type", sigSymbol("values", "Stack.Push")},
		{"type", sigSymbol("values", "Plain")},
	}
	for _, test := range cases {
		for _, op := range bothOperations {
			t.Run(test.name+"/"+op.name, func(t *testing.T) {
				root := copyFixture(t, signatureFixture)
				before := readTree(t, root)

				_, err := op.run(root, test.fn)

				assertErrorIs(t, err, refactor.ErrUnsupportedUse)
				assertNotBuildError(t, err)
				assertTreeUnchanged(t, root, before)
			})
		}
	}
}

// Rule 1: a missing symbol wraps symbols.ErrNotFound.
func TestSignatureMissingSymbolWrapsErrNotFound(t *testing.T) {
	for _, fn := range []symbols.Symbol{
		sigSymbol("values", "Nope"),
		sigSymbol("values", "Box.Nope"),
		sigSymbol("nowhere", "Passed"),
	} {
		for _, op := range bothOperations {
			t.Run(fn.String()+"/"+op.name, func(t *testing.T) {
				root := copyFixture(t, signatureFixture)
				before := readTree(t, root)

				_, err := op.run(root, fn)

				assertErrorIs(t, err, symbols.ErrNotFound)
				assertTreeUnchanged(t, root, before)
			})
		}
	}
}

// Stage 4 rule 1: a root without go.mod is an ordinary error.
func TestSignatureRootWithoutGoMod(t *testing.T) {
	for _, op := range bothOperations {
		t.Run(op.name, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, root, "calc/calc.go", "package calc\n\n// Drop ignores unused.\nfunc Drop(v, unused int) int { return v }\n")
			before := readTree(t, root)

			if _, err := op.run(root, sigSymbol("calc", "Drop")); err == nil {
				t.Fatal("want an error for a root without go.mod, got nil")
			}
			assertTreeUnchanged(t, root, before)
		})
	}
}

// undefinedTypeParameter has a type the build rejects; rule 6 leaves that to the build.
var undefinedTypeParameter = refactor.Parameter{Name: "flag", Type: "Undefined", Default: "nil"}

// Rule 6 and stage 4 rules 2 and 3: a type that does not exist fails the build, every file is restored and still listed.
func TestAddParameterBuildFailureRestoresFiles(t *testing.T) {
	root := copyFixture(t, signatureFixture)
	before := readTree(t, root)

	written, err := refactor.AddParameter(context.Background(), root, sigSymbol("calc", "Scale"), undefinedTypeParameter, -1, refactor.Options{})

	var buildErr *editset.BuildError
	if !errors.As(err, &buildErr) {
		t.Fatalf("want *editset.BuildError, got %T: %v", err, err)
	}
	assertTreeUnchanged(t, root, before)
	assertReturnedPathsShape(t, written)
	want := absolutePaths(root, scaleChangedFiles)
	if strings.Join(written, "\n") != strings.Join(want, "\n") {
		t.Errorf("returned files after a failed build: want %v, got %v", want, written)
	}
}

// Stage 4 rule 2: NoBuild keeps a result that would not build.
func TestAddParameterNoBuildSkipsTheBuild(t *testing.T) {
	root := copyFixture(t, signatureFixture)
	before := readTree(t, root)

	written, err := refactor.AddParameter(context.Background(), root, sigSymbol("calc", "Scale"), undefinedTypeParameter, -1, refactor.Options{NoBuild: true})
	if err != nil {
		t.Fatalf("AddParameter with NoBuild: %v", err)
	}

	assertWritten(t, root, before, written, scaleChangedFiles, nil)
	assertContains(t, root, "calc/calc.go", "func Scale(a, b int, flag Undefined) int {")
	assertMarkedLines(t, root, markedLines{{"use/use.go", "scale-other"}: "total := calc.Scale(4, 5, nil)"})
}

// Rules 4, 12 and 13: removing either name of a group keeps the other with the type, and every call drops that argument.
func TestRemoveParameterFromGroup(t *testing.T) {
	cases := []struct {
		name    string
		fn      symbols.Symbol
		param   string
		changed []string
		decl    string
		calls   markedLines
	}{
		{"last name of the group", sigSymbol("trim", "First"), "b",
			[]string{"trim/trim.go", "trim/trim_test.go", "trimuse/trimuse.go"},
			"func First(a int) int {", markedLines{
				{"trim/trim.go", "first-local"}:       "total := First(1)",
				{"trim/trim_test.go", "first-test"}:   "if First(5) != 5 {",
				{"trimuse/trimuse.go", "first-other"}: "total := trim.First(1)",
			}},
		{"first name of the group", sigSymbol("trim", "Second"), "a",
			[]string{"trim/trim.go", "trimuse/trimuse.go"},
			"func Second(b int) int {", markedLines{
				{"trim/trim.go", "second-local"}:       "total += Second(4)",
				{"trimuse/trimuse.go", "second-other"}: "total += trim.Second(4)",
			}},
		{"single blank parameter", sigSymbol("trim", "Blank"), "_",
			[]string{"trim/trim.go", "trimuse/trimuse.go"},
			"func Blank(v int) int {", markedLines{
				{"trim/trim.go", "blank-local"}:       "total += Blank(6)",
				{"trimuse/trimuse.go", "blank-other"}: "total += trim.Blank(1)",
			}},
		{"method parameter", sigSymbol("trim", "Meter.Mark"), "label",
			[]string{"trim/trim.go", "trimuse/trimuse.go"},
			"func (m Meter) Mark(n int) int {", markedLines{
				{"trimuse/trimuse.go", "mark-method"}: "total += meter.Mark(1)",
				{"trimuse/trimuse.go", "mark-expr"}:   "total += trim.Meter.Mark(meter, 2)",
			}},
		{"conversion argument is pure", sigSymbol("impure", "DropConv"), "unused",
			[]string{"impure/impure.go"},
			"func DropConv(v int) int {", markedLines{
				{"impure/impure.go", "conv"}: "total += DropConv(4)",
			}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := copyFixture(t, signatureFixture)
			before := readTree(t, root)

			written := mustRemoveParameter(t, root, test.fn, test.param)

			assertSignatureOutcome(t, root, before, written, test.changed)
			assertContains(t, root, test.changed[0], test.decl)
			assertMarkedLines(t, root, test.calls)
		})
	}
}

// Rule 12: removing the variadic parameter drops every trailing argument, a spread included.
func TestRemoveVariadicParameterDropsTrailingArguments(t *testing.T) {
	root := copyFixture(t, signatureFixture)
	before := readTree(t, root)

	written := mustRemoveParameter(t, root, sigSymbol("trim", "Tail"), "xs")

	assertSignatureOutcome(t, root, before, written, []string{"trim/trim.go", "trim/trim_test.go", "trimuse/trimuse.go"})
	assertContains(t, root, "trim/trim.go", "func Tail(label string) string {")
	assertMarkedLines(t, root, markedLines{
		{"trim/trim.go", "tail-local"}:        `_ = Tail("local")`,
		{"trim/trim_test.go", "tail-test"}:    `if Tail("t") != "t" {`,
		{"trimuse/trimuse.go", "tail-none"}:   `_ = trim.Tail("a")`,
		{"trimuse/trimuse.go", "tail-list"}:   `_ = trim.Tail("b")`,
		{"trimuse/trimuse.go", "tail-spread"}: `_ = trim.Tail("c")`,
	})
}

// Rule 11: a read, a plain assignment and a use inside a function literal all wrap ErrParameterUsed.
func TestRemoveParameterUsedWrapsErrParameterUsed(t *testing.T) {
	for _, fn := range []symbols.Symbol{
		sigSymbol("used", "Read"),
		sigSymbol("used", "Assign"),
		sigSymbol("used", "Captured"),
	} {
		t.Run(fn.Name, func(t *testing.T) {
			root := copyFixture(t, signatureFixture)
			before := readTree(t, root)

			_, err := refactor.RemoveParameter(context.Background(), root, fn, "a", refactor.Options{})

			assertErrorIs(t, err, refactor.ErrParameterUsed)
			assertNotBuildError(t, err)
			assertTreeUnchanged(t, root, before)
		})
	}
}

// Rule 13: an argument with a call, a receive or a function literal wraps ErrUnsupportedUse naming the call site.
func TestRemoveParameterImpureArgumentWrapsErrUnsupportedUse(t *testing.T) {
	for _, test := range []struct{ name, marker string }{
		{"DropCall", "call"},
		{"DropRecv", "recv"},
		{"DropLit", "lit"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := copyFixture(t, signatureFixture)
			before := readTree(t, root)

			_, err := refactor.RemoveParameter(context.Background(), root, sigSymbol("impure", test.name), "unused", refactor.Options{})

			assertErrorIs(t, err, refactor.ErrUnsupportedUse)
			assertNotBuildError(t, err)
			line, _ := rfMarkerLine(t, root, "impure/impure.go", test.marker)
			assertErrorNamesLine(t, err, "impure/impure.go", line)
			assertTreeUnchanged(t, root, before)
		})
	}
}

// Rule 10: an unknown name, the receiver, and _ when several parameters are _ are ordinary errors; unknown names list the parameters.
func TestRemoveParameterNotAParameterIsAnOrdinaryError(t *testing.T) {
	cases := []struct {
		name      string
		fn        symbols.Symbol
		param     string
		mentioned []string
	}{
		{"unknown name", sigSymbol("trim", "Tail"), "missing", []string{"label", "xs"}},
		{"receiver", sigSymbol("trim", "Meter.Mark"), "m", []string{"label"}},
		{"several blanks", sigSymbol("trim", "Blanks"), "_", nil},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := copyFixture(t, signatureFixture)
			before := readTree(t, root)

			_, err := refactor.RemoveParameter(context.Background(), root, test.fn, test.param, refactor.Options{})

			assertOrdinaryError(t, err)
			for _, name := range test.mentioned {
				if !strings.Contains(err.Error(), name) {
					t.Errorf("error must name the parameter %q: %v", name, err)
				}
			}
			assertTreeUnchanged(t, root, before)
		})
	}
}
