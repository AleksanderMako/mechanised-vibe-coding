# Stage 11: duplicates

One package that finds statement sequences repeated across the functions of
a module, so an agent sees "these two functions share the same first twelve
statements" before it extracts them by hand and anchors a text replace on a
block that exists twice. It is the analysis half of extraction; stage 12
reuses its matching rules to replace every occurrence with one call.

Built on `golang.org/x/tools/go/packages` with full type information, so
"the same" is decided on resolved objects, not on identifier text. Works on
a module checkout given by `Root`. Never uses the current working directory.

---

## Definitions

- A **statement list** is the `[]ast.Stmt` of one `*ast.BlockStmt`: a
  function body, or the block of an `if`, `else`, `for`, `range`, `switch`
  case, `select` case or bare block, at any nesting depth. Function literals
  are walked too; their body is a statement list of the enclosing top level
  function.
- A **range** is a run of consecutive statements of one statement list,
  `Start` to `End` inclusive, counted in statements. Its line span is the
  first line of the first statement to the last line of the last statement.
- A **local object** is a `types.Object` declared inside the top level
  function that holds the range: a parameter, a named result, the receiver,
  a variable, a constant, a label or a type declared in the body, at any
  depth, including inside function literals.
- The **shape** of a range is its statements printed by `go/printer` after
  the following rewrite, with every comment removed:
  1. every identifier that resolves to a local object is replaced by `_N`,
     where `N` is the index of that object's first occurrence in the range,
     counting from 0 and in source order;
  2. every other identifier is replaced by the identity of the object it
     resolves to: package path and name for a package level object
     (`"io.EOF"`); package path, receiver type and name for a method
     (`"example.com/m/db.DB.Query"`); the declaring struct's identity and
     the field name for a field, so `A.N` and `B.N` of one package differ
     and a promoted field is the field of the type that declares it; the
     imported package's path for a package name (`fmt` in `fmt.Println` is
     `"fmt"` in every file); `types.Object.Name()` for universe objects
     (`"nil"`, `"len"`, `"error"`); the identifier text for an identifier
     with no object (a field name in a keyed composite literal of an
     unresolved type, a label). The variable of a type switch
     (`switch v := x.(type)`) is a local;
  3. basic literals keep their text, so `"a"` and `"b"` differ, and `1` and
     `0x1` differ.
  Two ranges with equal shape are **duplicates** of each other. Position
  information, whitespace, comments, redundant parentheses and the names of
  local objects never make two ranges differ (`if (x)` and `if x` are the
  same, as go/printer prints them); the comparison is structural, so a
  difference go/printer would hide never counts as the same either. An identifier that resolves to a local object
  declared *outside* the range (a parameter, a variable of an outer block)
  and one declared *inside* the range are both `_N`; stage 12 tells them
  apart, this stage does not.
- A **group** is a set of two or more ranges with the same shape that is
  **maximal**: there is no statement list position before every range and
  no position after every range that would extend all of them to a longer
  common shape. Groups are chosen longest first by statement count; among
  equal counts the shape whose occurrences span more source bytes is chosen
  first, so an outer list's group is chosen before a group in a block it
  contains. An occurrence of a shape is **covered** when it overlaps, by
  source span in the same file, a range of a group already chosen. A shape is a group of its own, with all of
  its occurrences (covered ones included), only when at least one
  occurrence is not covered; a shape whose occurrences are all covered is
  not reported.
- Two ranges of one group never overlap. When a shape overlaps itself
  (`x++; x++; x++` contains `x++; x++` twice), the occurrences are taken
  left to right without overlap, before coverage is decided.

## Exported API

```go
package duplicates

// Options controls loading and the smallest range reported.
type Options struct {
	Patterns      []string                         // package patterns relative to Root; empty means ./...
	ExcludeTests  bool                             // leave _test.go files out
	MinStatements int                              // shortest range reported; 0 means 3
	Strict        bool                             // any broken package is an error
	Logf          func(format string, args ...any) // one line per tolerated broken package; nil means silent
}

// Range is one occurrence of a repeated statement sequence.
type Range struct {
	Package    string // import path of the package the function is in
	File       string // absolute path
	Function   string // "Name" or "Type.Method" of the top level function holding the range
	Test       bool   // the file is a _test.go file
	StartLine  int    // first line of the first statement
	EndLine    int    // last line of the last statement
	Statements int    // number of statements in the range
}

// Group is one repeated statement sequence and every place it occurs.
type Group struct {
	Statements int     // number of statements in each range
	Ranges     []Range // two or more, sorted by Package, File, StartLine
}

// Find lists every group of duplicated statement sequences of at least
// opts.MinStatements statements in the loaded packages, longest first.
func Find(ctx context.Context, root string, opts Options) ([]Group, error)
```

## Behaviour

1. `root` without `go.mod` is an ordinary error. Packages are loaded as
   `symbols` loads them (stage 3 rules 1 to 3, stage 9): test variants
   included unless `ExcludeTests`; with `ExcludeTests` neither `_test.go`
   files nor external test packages are scanned.
2. Broken packages follow stage 9: with `Strict` the first broken package
   is an ordinary error and no result is returned. Otherwise a broken
   package is still scanned with the type information the checker produced,
   gets the log line `duplicates: package %s has errors, results there are
   best effort: %v`, and identifiers it could not resolve count as
   identifiers with no object (definition, rewrite 2). Each broken package
   ID is logged once, so `p` and `p [p.test]` get one line each when both
   are broken.
3. Every function declaration with a body in every scanned file is walked,
   methods included. Generated files (`ast.IsGenerated`) are scanned like
   any other; a caller who does not want them filters on `File`.
4. `MinStatements` below 0 is an ordinary error. 0 means 3. A group whose
   ranges have fewer statements than `MinStatements` is not reported; a
   longer group is reported whole even when a sub-range would also
   qualify, per the definition of maximal.
5. A statement list shorter than `MinStatements` contributes no range.
   Ranges never cross a block boundary: the statements of an `if` body and
   the statements that follow the `if` are in different lists. A duplicated
   `if` statement counts as one statement of the outer list; its body is
   also scanned as a list of its own, and a group found there is reported
   only when it is not entirely covered by a group of the outer list at
   every occurrence (the inner occurrence is inside the outer range in
   every member of the outer group).
6. Two ranges from the same function, and two ranges from the same
   statement list, can be in one group when they do not overlap. A range
   can only be in one group.
7. `Function` is the top level declaration's name, `Type.Method` for a
   method with the receiver's base type name (pointer stripped, type
   parameters stripped), also for ranges inside a function literal nested
   in it. `Test` is true for `_test.go` files.
8. Groups are sorted by `Statements` descending, then by the first range's
   `Package`, `File`, `StartLine` ascending. Within a group ranges are
   sorted by `Package`, `File`, `StartLine`, `EndLine`. `Package` of a
   range in an external test package is that package's path (`p_test`).
9. A test variant of a package (`p [p.test]`) and the package itself hold
   the same files; a range is reported once per file position, never twice
   because two variants were loaded.
10. The result is empty, not nil, when nothing repeats. Loading and
    walking is cancelled through `ctx`.

---

## cmd/mvc

A new action in the `symbols` group:

```
mvc symbols dups -root DIR [-pkg P]... [-no-tests] [-min N] [-strict] [-json]
```

11. `-min N` sets `MinStatements`; default 3; a negative value is a usage
    error (exit 2). `-no-tests`, `-strict`, `-pkg`, `-root` and `-json`
    keep their meaning. Positional arguments are a usage error.
12. Text output prints one block per group: a header line
    `STATEMENTS<TAB>OCCURRENCES` giving the two counts, then one line per
    range, indented by one tab: `FILE:STARTLINE-ENDLINE<TAB>FUNCTION`.
    Groups are separated by one empty line; no trailing empty line.
13. Exit 1 when at least one group was found, 0 when none. `-json` prints
    the `[]duplicates.Group`, `[]` when none, with the same exit codes.
14. The action help names the shape rule in one sentence: local variable
    names do not matter, everything else must resolve to the same thing.

## Out of scope

Near duplicates (one statement differs), duplicated expressions below the
statement level, duplication across modules, duplicates that span two
statement lists, and any rewriting; stage 12 extracts.
