# Stage 15: change signature

A follow-up to `refactor` (stage 4): add a parameter to a function or
method with a default argument written at every call site, and remove a
parameter the body does not use together with its argument everywhere.
`rename` changes a name; this changes the shape, which is the other half
of what a text replace across call sites gets wrong.

No existing exported signature changes. `refactor` gains two functions,
one type and one sentinel; `cmd/mvc` gains an action.

---

## Definitions

- The **function** is a package level function `Name` or a method
  `Type.Method` declared in the loaded packages. Function literals,
  function typed variables and interface methods are out of scope
  (`ErrUnsupportedUse`).
- A **call site** is a call expression whose callee resolves to the
  function: `f(args)`, `x.M(args)`, `pkg.f(args)`, also through an
  embedded field, and also `T.M(recv, args)` and `(*T).M(recv, args)`
  method expressions when called directly. A method value `x.M` not
  called, a method expression not called, a function used as a value
  (`g := f`, `apply(f)`), and a function passed where a function type is
  expected, are **value uses**.
- The **default** is Go source text of one expression, parsed with
  `parser.ParseExpr`. Identifiers in it that resolve, in the function's
  package scope, to package level declarations or to imported package
  names are **package identifiers**; universe identifiers (`nil`, `true`,
  `0`) are not.

## Exported API additions

```go
package refactor

// Parameter describes a parameter to add.
type Parameter struct {
	Name    string // identifier
	Type    string // Go type expression as written in the function's package
	Default string // expression written at every call site
}

// ErrParameterUsed is wrapped when a removed parameter is used in the body.
var ErrParameterUsed = errors.New("parameter is used in the function body")

// AddParameter inserts param at index (0 based; -1 or len appends; before
// a variadic parameter when index is len and the function is variadic)
// and passes param.Default at every call site.
func AddParameter(ctx context.Context, root string, fn symbols.Symbol, param Parameter, index int, opts Options) ([]string, error)

// RemoveParameter removes the parameter named name, which the body must
// not use, and drops its argument at every call site.
func RemoveParameter(ctx context.Context, root string, fn symbols.Symbol, name string, opts Options) ([]string, error)
```

## Behaviour

Common rules 1 to 4 of stage 4 apply: loading, all or nothing writes,
goimports, build and restore, written files sorted.

Both:

1. `fn` must resolve to a function or method as defined; a missing symbol
   wraps `symbols.ErrNotFound`, anything else wraps `ErrUnsupportedUse`.
   A method of a generic type, a generic function, wraps
   `ErrUnsupportedUse`.
2. Any value use of the function wraps `ErrUnsupportedUse` and the error
   names the first one (by file, then offset) as `FILE:LINE:COL` with the
   absolute file path, since a function value has a fixed type that the
   change would break. A call whose argument list is
   a single multi value call (`f(g())`) wraps `ErrUnsupportedUse` the same
   way.
3. A method that implements an interface method of a loaded package, in
   the sense of stage 4 rule 22, wraps `ErrBreaksInterface`.
4. Call sites are rewritten in every loaded package, test files included.
   Call sites in generated files are rewritten like any other.

`AddParameter`:

5. `param.Name` must be a valid identifier that is not a keyword; `_` is
   allowed and skips the conflict checks; an invalid name wraps
   `ErrBadName`. `ErrConflict` is wrapped when the name is already
   declared in the function's own scope (a parameter, named result,
   receiver or a top level local of the body), or when the body uses an
   outer declaration of that name that the parameter would shadow (a
   package level declaration, an import name of the file, or a universe
   name such as `len`). Adding a named parameter to a function whose
   parameters are unnamed (`func f(int)`) is an ordinary error.
6. `param.Type` must parse as a type expression (`parser.ParseExpr` and
   the result is a type form); a parse failure is an ordinary error. The
   text is inserted verbatim into the parameter list. Identifiers in it
   are not resolved; the build catches a wrong type.
7. `param.Default` must parse as an expression, else an ordinary error.
   It is inserted verbatim at call sites in the function's package. At a
   call site in another package every package identifier is qualified
   with that package's import name there (the import is added when
   missing, per stage 4 rule 2), and an unexported package identifier
   wraps `ErrUnsupportedUse` because the other package cannot name it.
   `param.Default` empty is an ordinary error.
8. `index` beyond `len(params)` or below -1 is an ordinary error. The
   parameter is written as `name Type` in its own group; neighbouring
   grouped parameters (`a, b int`) are left as they are (inserting in the
   middle of such a group splits it: `a int, name Type, b int`).
9. At every call site the default is inserted at the argument position
   `index`. A variadic call `f(xs...)` with `index` at the end is
   inserted before `xs...`.

`RemoveParameter`:

10. `name` must be a parameter of the function, else an ordinary error
    naming the parameters. A receiver is not a parameter. `_` names one
    parameter only when it is the only `_`; with several, the caller must
    use `AddParameter`'s opposite by position, which is out of scope, so
    several `_` is an ordinary error.
11. Any use of the parameter in the body, function literals in the body
    included, wraps `ErrParameterUsed`. A parameter that is only assigned
    (`name = x`) counts as used.
12. The parameter is removed from its group; the last name of a group
    takes the type with it (`a, b int` minus `b` is `a int`; minus `a` is
    `b int`). A variadic parameter can be removed; every call site then
    loses all trailing arguments from that position, including a `xs...`
    spread.
13. At every call site the argument at the parameter's position is
    dropped. An argument that is not pure (stage 13 definition: it has a
    call, a receive or a function literal) wraps `ErrUnsupportedUse`
    naming the call site, since dropping it would change behaviour.

---

## cmd/mvc

A new action in the `refactor` group:

```
mvc refactor signature -root DIR [-pkg P]... [-no-build] [-strict] [-json] (-add NAME:TYPE=DEFAULT [-at N] | -remove NAME) SYMBOL
```

14. Exactly one of `-add` and `-remove`; both or neither is a usage error.
    `-add` takes `NAME:TYPE=DEFAULT` where `TYPE` runs from the first colon
    to the first `=` and `DEFAULT` is everything after it (so a default may
    contain `=` inside, and a type may not); a missing colon or `=` is a
    usage error. `-at N` is the index, default -1 (append); with `-remove`
    it is a usage error.
15. Output is the written files one per line, or a JSON array with
    `-json`, as the other refactor actions print. Errors exit 2 with one
    `mvc: ` line.

## Out of scope

Reordering parameters, changing a parameter's type, changing results,
function values and interface methods, generic functions, and inferring a
default from the body.
