# Stage 16: affected tests

A follow-up to `verify` (stage 2). `verify changed` lists the packages a
change touched; `verify run` tests those packages whole. After a refactor
that is meant to preserve behaviour the useful question is narrower: which
test functions exercise the declarations whose bodies changed, and do they
still pass. This stage computes that set from the diff and the static call
graph and runs exactly those tests.

No existing exported signature changes. `verify` gains two functions and
three types; `cmd/mvc` gains an action.

---

## Definitions

- The **base** is a git revision; the comparison is the working tree
  (staged, unstaged and untracked files) against it, like `ChangedPackages`
  with `HEAD`.
- A **changed declaration** is a top level function or method of a `.go`
  file under `Root` (not under `testdata` or `vendor`) that is new, or
  whose source bytes, doc comment excluded, differ between the base and
  the working tree, or that exists at the base and not in the working
  tree (deleted). Package level variables, constants and types count too
  when their declaration text differs; they are named as `Name`,
  functions `Name`, methods `Type.Method` (receiver base type, pointer
  and type parameters stripped). A file that is new counts every
  declaration as changed; a deleted file counts every declaration at the
  base as deleted. A `_test.go` file's declarations count too (a changed
  test function is affected by itself).
- The **reachability** from a test to a declaration: a test function `T`
  (a `func TestXxx(*testing.T)` in a `_test.go` file, including external
  test packages) **reaches** a declaration `D` when `T`'s body references
  `D`, or references a function, method, variable or constant whose
  declaration reaches `D`, through any depth, within the loaded packages.
  References are identifier uses as `symbols.References` finds them;
  dynamic dispatch through interfaces is not followed. Tests reach
  deleted declarations through nothing; a deleted declaration is reported
  but affects no test.

## Exported API additions

```go
package verify

// AffectedOptions controls Affected.
type AffectedOptions struct {
	Root     string   // module root, required
	Base     string   // git revision; empty means HEAD
	Patterns []string // packages to load for reachability, relative to Root; empty means ./...
	Race     bool     // pass -race when running
	Run      bool     // run the affected tests after computing them
}

// Changed is one changed declaration.
type Changed struct {
	Package string // import path
	Name    string // "Name" or "Type.Method"
	File    string // absolute path, the working tree file, or the base file's path for a deletion
	Deleted bool
}

// AffectedTest is one test that reaches a changed declaration.
type AffectedTest struct {
	Package string   // the package pattern to pass to go test, "./dir" relative to Root
	Name    string   // TestXxx
	File    string   // absolute path
	Reaches []string // the changed declarations it reaches, as "import/path.Name", sorted
}

// AffectedReport is what Affected found and, with Run, what go test said.
type AffectedReport struct {
	Changed []Changed      // sorted by Package, Name
	Tests   []AffectedTest // sorted by Package, Name
	Ran     bool           // Run was set and there was at least one test
	OK      bool           // every run passed; true when nothing ran
	Output  string         // go test output, verbatim, when a run failed; empty otherwise
}

// Affected lists the changed declarations and the tests that reach them,
// and runs those tests when opts.Run.
func Affected(ctx context.Context, opts AffectedOptions) (AffectedReport, error)
```

## Behaviour

1. `Root` empty or without `go.mod` is an ordinary error; `Root` outside
   a git work tree is an ordinary error; a `Base` git cannot resolve is an
   ordinary error naming it.
2. Changed declarations are found by parsing the working tree file and the
   base file (`git show BASE:path`) with `go/parser`, matching
   declarations by name (and receiver type for methods) within the
   package directory, so a declaration moved between files of one package
   is changed only if its text changed, and comparing the text of each
   declaration printed by `go/printer` with its doc comment and trailing
   line comment left out and the comments inside it kept, so an edit to a
   comment inside a body counts, spacing inside a line does not, and a
   blank line added between statements does. Every name of a multi name
   spec is its own declaration, all changed when the spec text differs. A file that does not parse at
   the base or in the working tree is an ordinary error naming it.
3. Reachability uses full type information of the loaded packages
   (`Patterns`, tests included); packages outside `Patterns` contribute
   neither tests nor edges, so a path that runs through an unloaded
   package is not seen. Only functions, methods, variables and constants
   pass reachability on; a type is reached but its methods and fields are
   not followed from it. Broken packages are an ordinary error: a wrong
   answer here is worse than none.
4. `Tests` holds every test function of the loaded packages that reaches
   at least one changed declaration, with `Reaches` listing them.
   Subtests are not separate entries. A test function whose own
   declaration changed reaches itself.
5. With `Run` and at least one test, the tests are run per package as
   `go test -count=1 [-race] -run '^(Name1|Name2)$' ./dir` from `Root`
   with the inherited environment, one invocation per package pattern,
   in `Package` order; `Ran` is true, `OK` is true when every invocation
   exited 0, `Output` holds the concatenated output of failed invocations
   only. With `Run` and no test, `Ran` is false and `OK` is true.
6. Without `Run`, `Ran` is false, `OK` is true, `Output` empty.
7. A clean tree gives empty non nil `Changed` and `Tests`.

---

## cmd/mvc

A new action in the `verify` group:

```
mvc verify affected -root DIR [-base REV] [-pkg P]... [-race] [-run] [-json]
```

8. Text output: one `changed<TAB>import/path.Name` line per changed
   declaration (`deleted` instead of `changed` for deletions), then one
   `test<TAB>./dir<TAB>TestName<TAB>REACHES` line per affected test with
   `REACHES` the comma separated `Reaches`, then with `-run` a final
   `tests<TAB>OK|FAIL<TAB>N` line where N is the number of tests run, and
   the go test output verbatim after it when a run failed.
9. Exit 1 when `-run` was given and a test failed, 0 otherwise. `-json`
   prints the `verify.AffectedReport`.
10. The help explains that reachability is static and does not follow
    interface dispatch.

## Out of scope

Dynamic dispatch, test selection by coverage data, running benchmarks or
examples, and comparing against a remote branch without fetching.
