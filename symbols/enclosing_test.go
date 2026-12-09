package symbols_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/AleksanderMako/mechanised-vibe-coding/symbols"
)

// enclosingModulePath is the module path declared in testdata/enclosing/go.mod.
const enclosingModulePath = "example.com/enclosing"

// encSym builds a Symbol in the enclosing fixture module.
func encSym(packageDir, name string) symbols.Symbol {
	return symbols.Symbol{Package: enclosingModulePath + "/" + packageDir, Name: name}
}

// The stage 14 fixture symbols.
var (
	encF         = encSym("lib", "F")
	encG         = encSym("lib", "G")
	encX         = encSym("lib", "X")
	encC         = encSym("lib", "C")
	encStoreAll  = encSym("lib", "Store.*")
	encStoreAdd  = encSym("lib", "Store.Add")
	encStoreLen  = encSym("lib", "Store.Len")
	encUsePtr    = encSym("use", "Ptr")
	encUseStore  = encSym("use", "Store")
	encAllInputs = []symbols.Symbol{encF, encG, encX, encC, encStoreAll, encUsePtr, encUseStore}
)

// wantEnclosing is one expected reference: where it is, what it uses and which declaration holds it.
type wantEnclosing struct {
	file      string // slash separated, relative to the fixture root
	marker    string
	symbol    symbols.Symbol
	enclosing string
}

// assertEnclosing checks got holds exactly the wanted references, each with the wanted Enclosing.
func assertEnclosing(t *testing.T, root string, got []symbols.Reference, want []wantEnclosing) {
	t.Helper()
	assertSortedAndUnique(t, got)

	wantByKey := make(map[string]wantEnclosing, len(want))
	for _, expected := range want {
		line := markerLine(t, root, expected.file, expected.marker)
		absolute := filepath.Join(root, filepath.FromSlash(expected.file))
		wantByKey[symRefKey(absolute, line, expected.symbol)] = expected
	}

	gotKeys := make(map[string]bool, len(got))
	for _, ref := range got {
		key := symRefKey(ref.File, ref.Line, ref.Symbol)
		gotKeys[key] = true
		expected, ok := wantByKey[key]
		if !ok {
			t.Errorf("unexpected reference %s (enclosing %q): %q", key, ref.Enclosing, ref.Context)
			continue
		}
		if ref.Enclosing != expected.enclosing {
			t.Errorf("reference at marker %s: want Enclosing %q, got %q", expected.marker, expected.enclosing, ref.Enclosing)
		}
	}
	for key, expected := range wantByKey {
		if !gotKeys[key] {
			t.Errorf("missing reference at marker %s (%s)", expected.marker, key)
		}
	}
}

// Rule 1: a function's references, one per kind of enclosing declaration, through References and ReferencesTo.
func TestEnclosingOfFunctionReferences(t *testing.T) {
	root := copyFixture(t, "enclosing")
	want := []wantEnclosing{
		{"use/use.go", "plain", encF, "Plain"},
		{"use/use.go", "value-recv", encF, "Value.Get"},
		{"use/use.go", "ptr-recv", encF, "Ptr.Get"},
		{"use/use.go", "generic-recv", encF, "Store.Method"},
		{"use/use.go", "literal", encF, "Outer"},
		{"use/use.go", "var", encF, "x"},
		{"use/use.go", "grouped", encF, "a"},
		{"use/use.go", "block-first", encF, "blockFirst"},
		{"use/use.go", "var-literal", encF, "handler"},
		{"use/use_test.go", "test", encF, "TestUse"},
	}
	for _, lookup := range bothLookups {
		t.Run(lookup.name, func(t *testing.T) {
			refs, err := lookup.call(t, root, encF, symbols.Options{})
			if err != nil {
				t.Fatalf("%s(%s): %v", lookup.name, encF, err)
			}
			assertEnclosing(t, root, refs, want)
		})
	}
}

// Rule 1: both names of a grouped spec are enclosed by the first; a var block encloses by spec, not by block.
func TestEnclosingOfGroupedVariableSpecs(t *testing.T) {
	root := copyFixture(t, "enclosing")
	for _, lookup := range bothLookups {
		t.Run(lookup.name, func(t *testing.T) {
			refs, err := lookup.call(t, root, encG, symbols.Options{})
			if err != nil {
				t.Fatalf("%s(%s): %v", lookup.name, encG, err)
			}
			assertEnclosing(t, root, refs, []wantEnclosing{
				{"use/use.go", "grouped", encG, "a"},
				{"use/use.go", "block-second", encG, "blockSecond"},
			})
		})
	}
	// F and G on the one grouped line are both enclosed by a.
	refs := referencesToOf(t, root, []symbols.Symbol{encF, encG}, symbols.Options{})
	groupedLine := markerLine(t, root, "use/use.go", "grouped")
	var onLine []symbols.Reference
	for _, ref := range refs {
		if ref.Line == groupedLine && filepath.Base(ref.File) == "use.go" {
			onLine = append(onLine, ref)
		}
	}
	if len(onLine) != 2 {
		t.Fatalf("want the uses of F and G on the grouped line, got %+v", onLine)
	}
	for _, ref := range onLine {
		if ref.Enclosing != "a" {
			t.Errorf("grouped spec reference to %s: want Enclosing %q, got %q", ref.Symbol, "a", ref.Enclosing)
		}
	}
}

// Rule 1: a type used in parameter and result lists, in a struct field and as a variable type.
func TestEnclosingOfTypeReferences(t *testing.T) {
	root := copyFixture(t, "enclosing")
	for _, lookup := range bothLookups {
		t.Run(lookup.name, func(t *testing.T) {
			refs, err := lookup.call(t, root, encX, symbols.Options{})
			if err != nil {
				t.Fatalf("%s(%s): %v", lookup.name, encX, err)
			}
			assertEnclosing(t, root, refs, []wantEnclosing{
				{"use/use.go", "param", encX, "Params"},
				{"use/use.go", "result", encX, "Params"},
				{"use/use.go", "type-field", encX, "T"},
				{"use/use.go", "var-type", encX, "typed"},
			})
		})
	}
}

// Rule 1: a reference in a constant declaration is enclosed by the constant.
func TestEnclosingOfConstantReference(t *testing.T) {
	root := copyFixture(t, "enclosing")
	for _, lookup := range bothLookups {
		t.Run(lookup.name, func(t *testing.T) {
			refs, err := lookup.call(t, root, encC, symbols.Options{})
			if err != nil {
				t.Fatalf("%s(%s): %v", lookup.name, encC, err)
			}
			assertEnclosing(t, root, refs, []wantEnclosing{
				{"use/use.go", "const", encC, "k"},
			})
		})
	}
}

// Rule 1: a reference in the receiver list is enclosed by the method, with pointer and type parameters stripped.
func TestEnclosingOfReceiverListReferences(t *testing.T) {
	root := copyFixture(t, "enclosing")
	cases := []struct {
		symbol symbols.Symbol
		want   wantEnclosing
	}{
		{encUsePtr, wantEnclosing{"use/use.go", "ptr-recv-list", encUsePtr, "Ptr.Get"}},
		{encUseStore, wantEnclosing{"use/use.go", "generic-recv-list", encUseStore, "Store.Method"}},
	}
	for _, testCase := range cases {
		for _, lookup := range bothLookups {
			t.Run(testCase.symbol.Name+"/"+lookup.name, func(t *testing.T) {
				refs, err := lookup.call(t, root, testCase.symbol, symbols.Options{})
				if err != nil {
					t.Fatalf("%s(%s): %v", lookup.name, testCase.symbol, err)
				}
				assertEnclosing(t, root, refs, []wantEnclosing{testCase.want})
			})
		}
	}
}

// Rule 1: Type.* through ReferencesTo sets Enclosing, also inside a method of the generic type itself.
func TestEnclosingThroughMethodSetSymbol(t *testing.T) {
	root := copyFixture(t, "enclosing")
	refs := referencesToOf(t, root, []symbols.Symbol{encStoreAll}, symbols.Options{})
	assertEnclosing(t, root, refs, []wantEnclosing{
		{"lib/lib.go", "lib-add-twice", encStoreAdd, "Store.AddTwice"},
		{"lib/lib.go", "lib-add-twice-again", encStoreAdd, "Store.AddTwice"},
		{"use/use.go", "store-add", encStoreAdd, "UseStore"},
		{"use/use.go", "store-len", encStoreLen, "UseStore"},
	})
}

// Rule 1: every reference the fixture yields carries a non empty Enclosing, since none sits at file scope.
func TestEnclosingIsSetOnEveryReference(t *testing.T) {
	root := copyFixture(t, "enclosing")
	refs := referencesToOf(t, root, encAllInputs, symbols.Options{})
	if len(refs) == 0 {
		t.Fatal("the fixture has references, got none")
	}
	for _, ref := range refs {
		if ref.Enclosing == "" {
			t.Errorf("reference %s:%d:%d to %s has empty Enclosing", ref.File, ref.Line, ref.Column, ref.Symbol)
		}
	}
}

// positionKey identifies a reference by position alone.
func positionKey(ref symbols.Reference) string {
	return fmt.Sprintf("%s:%d:%d", ref.File, ref.Line, ref.Column)
}

// Rule 2: Enclosing changes neither order nor deduplication; ReferencesTo equals the sorted union of single lookups.
func TestEnclosingLeavesSortingAndDeduplicationUnchanged(t *testing.T) {
	root := copyFixture(t, "enclosing")
	// Each symbol named twice, and Store.Add both directly and through Store.*.
	repeated := slices.Concat(encAllInputs, encAllInputs, []symbols.Symbol{encStoreAdd})
	all := referencesToOf(t, root, repeated, symbols.Options{})
	assertSortedAndUnique(t, all)

	var union []symbols.Reference
	seen := map[string]bool{}
	for _, symbol := range encAllInputs {
		refs, err := symbols.References(t.Context(), root, symbol, symbols.Options{})
		if err != nil {
			t.Fatalf("References(%s): %v", symbol, err)
		}
		assertSortedAndUnique(t, refs)
		for _, ref := range refs {
			if !seen[positionKey(ref)] {
				seen[positionKey(ref)] = true
				union = append(union, ref)
			}
		}
	}
	slices.SortFunc(union, func(a, b symbols.Reference) int {
		switch {
		case referenceLess(a, b):
			return -1
		case referenceLess(b, a):
			return 1
		}
		return 0
	})
	if !slices.Equal(all, union) {
		t.Errorf("ReferencesTo must equal the sorted, deduplicated union of References, Enclosing included:\n got %+v\nwant %+v", all, union)
	}

	// Enclosing must not split one position into two: same positions with and without the repeats.
	single := referencesToOf(t, root, encAllInputs, symbols.Options{})
	if !slices.Equal(all, single) {
		t.Errorf("naming symbols twice changed the result:\n got %+v\nwant %+v", all, single)
	}
}
