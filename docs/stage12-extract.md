# Stage 12: extract function

A follow-up to `refactor` (stage 4): lift a range of statements out of a
function into a new function of the same package and replace the range with
a call. The parameters and results are computed from the data flow, not
typed by hand. With `All`, every other range of the package with the same
shape (stage 11) is replaced by the same call, which is how two functions
that share a twelve statement prefix get one helper in one command.

No existing exported signature changes. `refactor` gains one function, one
options type, one result type and two sentinels; `cmd/mvc` gains an action.

---

## Definitions

- A **range** is as in stage 11: a run of consecutive statements of one
  statement list, given here by `File`, `StartLine` and `EndLine`. The range
  covers every statement whose first line is at least `StartLine` and whose
  last line is at most `EndLine`, in one statement list; a statement that
  starts inside the line span but ends outside it, or the reverse, makes the
  range invalid. The **holder** is the top level function or method whose
  body contains the list; a range inside a function literal has the function
  literal as its **frame** instead, and the frame's parameters and results
  then play the role the holder's do below.
- A **local** is a local object of the holder as stage 11 defines it.
- The **inputs** of a range are the locals declared before the range (in
  the frame or an enclosing block, parameters, results and receiver
  included) that the range reads or writes, in order of first occurrence
  in the source text of the range. A local is dead on entry, and so not an
  input, when a statement of the range's own statement list (not inside a
  nested block, where the write may not happen on every path) writes the
  whole variable before any read of it in the range: a named result `err`
  that the range's first statement assigns, or a variable the range
  reassigns at its top level, is not passed in. A write of a field or
  element (`r.Filter.X = v`, `xs[0] = v`) is not a write of the whole
  variable. Such a local is an output under the next definition when it
  is used after the range. A dead on entry local that is neither read
  later in the range nor used after it stays an input, since a variable
  that is only written would not compile in the new function.
- The **outputs** of a range are the locals that are either declared in the
  range or assigned in the range, and used after the range in the frame
  (any later statement of the same list, or of an enclosing list, or a
  later iteration of an enclosing loop when the list is a loop body), in
  order of declaration or first assignment. A local declared before the
  range and only *read* in it is an input, not an output.
- A **shape** is as in stage 11. With `All`, a **match** is another range
  of the same package with the same shape whose statements map one to one
  onto the extracted range such that corresponding locals have identical
  types, the same inputs are declared outside the range and the same outputs
  are used after it. The inputs and outputs of a match are the locals that
  correspond to the inputs and outputs of the extracted range.

## Exported API additions

```go
package refactor

// ExtractOptions controls Extract. Options keeps its stage 4 and 9 meaning.
type ExtractOptions struct {
	Options
	All bool // also replace every match of the range in the package
}

// Extracted is what Extract wrote.
type Extracted struct {
	Written  []string // files written, absolute, sorted
	Function string   // the name of the new function
	Inputs   []string // parameter names, in signature order
	Outputs  []string // result names, in signature order, the "returned" and holder results excluded
	Replaced int      // ranges replaced by a call, the original included
}

// Sentinel errors, wrapped in the returned errors.
var (
	ErrBadRange      = errors.New("the lines do not cover whole statements of one block")
	ErrCannotExtract = errors.New("the range cannot be extracted")
)

// Extract moves the statements of file between startLine and endLine into a
// new package level function newName and replaces them with a call.
func Extract(ctx context.Context, root, file string, startLine, endLine int, newName string, opts ExtractOptions) (Extracted, error)
```

## Behaviour

Common rules 1 to 4 of stage 4 apply: loading, all or nothing writes,
goimports, build and restore, written files sorted. `file` is absolute or
relative to `root`; a file not in a loaded package is an ordinary error. A
broken file's package (stage 9) is an ordinary error, since the data flow
needs complete type information; other broken packages are tolerated and
logged as `refactor: ignoring package %s: %v`.

1. `newName` must be a valid identifier that is not a keyword and not `_`,
   else wraps `ErrBadName`. A package level declaration or an import name
   with that name in the file's package, or a predeclared name used in the
   package, wraps `ErrConflict`. A local of the holder named `newName` that
   is in scope at the range wraps `ErrConflict`.
2. `startLine > endLine`, a line outside the file, or a span that does not
   cover whole statements of exactly one statement list (definition) wraps
   `ErrBadRange`. A span that covers zero statements wraps `ErrBadRange`.
   Lines that hold no statement (blank lines, comments, the holder's
   signature line, closing braces) do not matter; what matters is the set
   of statements the span covers: they must all be members of one list,
   the outermost one covered (a compound statement covers its nested lists
   as part of itself), and no statement of that list may straddle the
   span.
3. The range wraps `ErrCannotExtract` when it contains: a `defer` (it would
   run at the wrong time); a labeled statement, `goto`, or a `break` or
   `continue` whose target is outside the range; a declaration of a type.
   A `return` inside a function literal is
   fine; a `return` of the frame is handled by rule 7. A generic holder (a
   function with type parameters or a method of a generic type) wraps
   `ErrCannotExtract` whatever the range contains. The error message
   contains `line N` with the first offending statement's line (the
   holder's line for a generic holder).
4. The new function is declared at package level in the same file,
   immediately after the holder's declaration, with the holder's doc
   comment untouched. Its name is `newName`. It is a function, never a
   method, also when the holder is a method; a receiver the range uses is
   an ordinary input.
5. Parameters are the inputs, in input order, each written as its own
   `name Type` group, with the declared type printed in the file's
   qualification (an imported type keeps the file's import name; the
   import is reused, the tool never adds one for a type already imported).
   Results are unnamed. A pointer input stays a pointer. An input that the
   range assigns and that is also an output is passed by value and returned
   (rule 6), never turned into a pointer. An input that the range assigns
   and that is *not* an output (the assignment is dead after the range) is
   a plain parameter.
6. Results are the outputs, in output order, with their types. The call
   site is `a, b := newName(x, y)` when every output is declared inside the
   range, `a, b = newName(x, y)` when every output was declared before it,
   and otherwise `ErrCannotExtract` ("outputs mix declared and assigned
   variables"), since Go has no statement that declares one and assigns the
   other; in the returned form of rule 7 the call site always declares, so
   the mix is allowed there. A range with no outputs produces a bare call
   statement. "Used after the range" is decided over the whole holder, so a
   variable the range assigns inside a function literal and the holder
   reads later is an output.
7. A `return` statement of the frame inside the range (not inside a
   function literal) makes the new function return, after the outputs, a
   `bool` named `returned` and then the frame's results in order. Every
   `return` in the range becomes `return <outputs' current values>, true,
   <its values>`, where an output whose declaration comes after that
   `return` in the range (the usual `x, err := f(); if err != nil { return
   nil, err }; y := g(x)` shape, returning before `y` exists) contributes
   the zero value of its type instead; a bare `return` of a frame with
   named results uses the result names. The end of the new function returns the outputs, `false`
   and the zero value of each frame result. The call site becomes
   ```go
   a, b, returned, r0, r1 := newName(x, y)
   if returned {
   	return r0, r1
   }
   ```
   with `r0, r1` named after the frame's named results when it has them,
   else `r0`, `r1`, ... A frame with no results gets `returned` only and
   `return`. When an output was declared before the range, the call site
   still uses `:=`, which is valid only when every such output is declared
   in the same statement list as the range; an output declared in an
   enclosing block wraps `ErrCannotExtract` ("returned form would shadow").
   A local named `returned`, or like an `rN` name the call site
   introduces, that is in scope at the range wraps `ErrConflict`; the
   frame's own named results are reused, not conflicts. When the range's last statement is a `return` and there are
   no outputs, the `returned` machinery is dropped: the new function
   returns the frame's results directly and the call site is `return
   newName(x, y)`.
8. Named results of the frame that the range assigns and that are not read
   after the range in the frame are still outputs when the frame has a
   `return` after the range that reads them, including a bare `return`.
   A bare `return` reads every named result.
9. Statements are moved verbatim with their comments. A comment that sits
   between the range and the previous or next statement stays with the
   holder. Blank lines inside the range are kept.
10. Variables of the frame that the range shadows (a `:=` in the range of a
    name that exists before it) are declared in the new function the same
    way and are not inputs. A name that is read before its shadowing
    declaration in the range would be both a parameter and a redeclaration
    in the new function, so it wraps `ErrCannotExtract`.
11. With `All`, every match in the file's package, its test files and its
    external test package included, is replaced by a call with the match's
    own inputs as arguments and outputs as assignees, under rules 6 and 7
    applied to the match's own frame. A match is skipped, not an error,
    when its call site would differ in form from the original's (rule 6
    declared versus assigned, rule 7 frame result types). A match in the
    external test package is replaced by the qualified call `p.NewName`
    when `newName` is exported and skipped when it is not, since `p_test`
    cannot see it. `Replaced` counts the
    ranges replaced, the original included. Without `All`, `Replaced` is
    1. A match never overlaps the extracted range or another match;
    overlapping candidates are skipped left to right.
12. `Inputs` and `Outputs` of `Extracted` are the parameter and result
    names in signature order; `Function` is `newName`.
13. After the rewrite the file is formatted by goimports (stage 4 rule 2);
    an input that becomes unused in the holder because the range was its
    only use is not a problem (it is a parameter now), but a variable the
    holder declared only to feed the range is still declared and used as
    an argument, so the build passes. The build failing for any other
    reason restores everything and returns `*editset.BuildError`.

---

## cmd/mvc

A new action in the `refactor` group:

```
mvc refactor extract -root DIR [-pkg P]... [-all] [-no-build] [-strict] [-json] FILE:START-END NEWNAME
```

14. `FILE:START-END` is the file (absolute or relative to `-root`) and the
    inclusive line span; `FILE:LINE` means one line; a malformed argument
    (no colon, non numeric lines) is a usage error (exit 2). A reversed
    span is well formed and reaches `Extract`, which rejects it. Exactly
    two positional arguments.
15. Text output prints `func NEWNAME(INPUTS) (OUTPUTS)` as a signature
    line using the names only (`func openAuction(ctx, r, response) (auction,
    err)`): `Inputs` comma separated inside the parentheses, then, when
    `Outputs` is not empty, a space and `Outputs` comma separated inside
    parentheses, nothing when empty (`returned` and frame results are not
    shown). Then `replaced N`, then the written files one per line. With
    `-json` the `refactor.Extracted`.
16. Errors go to stderr as `mvc: ...` with exit 2, like the other refactor
    actions.

## Out of scope

Extracting expressions, extracting into another package or file, extracting
a method, choosing pointer parameters, generic holders, and interactive
naming of results.
