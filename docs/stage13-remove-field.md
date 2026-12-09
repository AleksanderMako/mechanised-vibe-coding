# Stage 13: remove field

A follow-up to `refactor` (stage 4): delete a struct field together with
every write to it, and show every read that stops the deletion. Removing a
field by hand means finding the declaration, every keyed literal, every
assignment and every read across the module, and the reads are the ones a
text search misses. The plan form lists each use with the action the tool
would take, so an agent can review before it writes.

No existing exported signature changes. `refactor` gains two functions, two
types and one sentinel; `cmd/mvc` gains an action.

---

## Definitions

- The **field** is `Type.Field` of a struct type declared at package level;
  `Type` may be a defined type whose underlying type is a struct. A field of
  an anonymous struct, of a struct type declared inside a function, or an
  embedded field, is out of scope (`ErrUnsupportedUse`).
- A **use** is one identifier that resolves to the field's `*types.Var`,
  the declaration excluded: a selector `x.Field` (also through pointers and
  promoted through embedding), a keyed composite literal element
  `Field: v`, and the field's position in an unkeyed composite literal of
  the struct (which has no identifier; it is still a use, positioned at the
  element).
- An expression is **pure** when it contains no call expression (a
  conversion `T(x)` counts as pure; a builtin call such as `len(s)` does
  not), no channel receive, and no function literal. Purity matters because a deleted statement must not have had
  side effects.
- The **action** of a use is one of:
  - `delete-field`: the declaration itself;
  - `delete-element`: a keyed literal element `Field: v` with a pure `v`,
    or the field's element of an unkeyed literal when the value is pure;
    the element is removed, the literal is otherwise untouched, and an
    unkeyed literal stays unkeyed;
  - `delete-statement`: an assignment statement whose only left hand side
    is a selector of the field (`x.Field = v`, `x.Field += v`, `x.Field++`)
    whose right hand side, and whose `x`, are pure; the whole statement is
    removed;
  - `keep`: any other use, with a reason: `read` for a use that is not an
    assignment target or literal element, `impure` for a deletable form
    whose expression has side effects, `multi` for an assignment with
    several targets, `tag` is not used (struct tags are not uses).

## Exported API additions

```go
package refactor

// FieldUse is one use of a field and what RemoveField would do with it.
type FieldUse struct {
	symbols.Reference        // where; Kind is value for selectors and literals
	Action            string // delete-field, delete-element, delete-statement or keep
	Reason            string // for keep: read, impure or multi; empty otherwise
}

// FieldRemoval is the plan or the outcome of removing a field.
type FieldRemoval struct {
	Uses    []FieldUse // every use including the declaration, sorted like symbols.Reference
	Written []string   // files written, absolute, sorted; nil for a plan
}

// Kept reports the uses whose Action is keep, in order.
func (r FieldRemoval) Kept() []FieldUse

// ErrFieldRead is wrapped when a use keeps the field alive.
var ErrFieldRead = errors.New("the field is still read")

// PlanRemoveField lists what RemoveField would do, writing nothing.
func PlanRemoveField(ctx context.Context, root string, field symbols.Symbol, opts Options) (FieldRemoval, error)

// RemoveField deletes the field and every write to it, or fails with
// ErrFieldRead when any use is kept, writing nothing.
func RemoveField(ctx context.Context, root string, field symbols.Symbol, opts Options) (FieldRemoval, error)
```

## Behaviour

Common rules 1 to 4 of stage 4 apply to `RemoveField`. `PlanRemoveField`
loads the same way but never writes or builds.

1. `field` must resolve to a struct field as defined; anything else wraps
   `symbols.ErrNotFound` when it does not exist and `ErrUnsupportedUse`
   when it exists but is not a removable field (embedded field, field of a
   local or anonymous struct, a method, a package level variable). A field
   of a struct reached through a package level alias (`type T = struct{...}`)
   is accepted. A field declared in a package outside the loaded patterns
   is an ordinary error. `Reference.Symbol` on every use is `field` as
   given, also for a promoted use.
2. `Uses` holds the declaration first within its file position order (it
   is a use with `Action` `delete-field`, `Kind` `value`, `Context` the
   declaration line) and every other use found as `symbols.References`
   finds them, test files included, generated files included, each with
   its action and reason. Sorting is by `Package`, `File`, `Line`,
   `Column`. The slice is empty only when the field has no uses, which
   cannot happen since the declaration counts.
3. A declaration line that names several fields (`A, B int`) loses only
   the removed name and its comma; a spec with a single name goes whole. The field's doc comment and line comment go with it.
4. A keyed literal element is deleted with its trailing comma or, when it
   is the last element on a single line literal, the comma before it, so
   the literal stays well formed; the following formatting pass (stage 4
   rule 2) normalises the rest. An unkeyed literal of the struct loses the
   element at the field's index. A literal in a package other than the
   struct's that is unkeyed cannot exist for unexported fields; for
   exported ones it is handled the same.
5. A statement deletion removes the statement and its line comment. When
   the removed statement was the only statement of a block, the block
   stays empty; the build decides whether that is acceptable (an empty
   `if` body is valid Go).
6. `RemoveField` with any `keep` use wraps `ErrFieldRead`; the error
   message lists every kept use as `FILE:LINE:COL (REASON)` separated by
   `; `. The returned `FieldRemoval` carries the full plan (`Uses`), with
   `Written` nil, so the caller need not call `PlanRemoveField` again.
7. `RemoveField` without kept uses applies every deletion, formats, builds
   per stage 4 rule 2 and returns `Written`. A deletion that leaves a
   variable unused (`v := 1; x.Field = v`) makes the build fail and the
   operation is restored with `*editset.BuildError`, which is the intended
   outcome.
8. Removing a field that an interface method set depends on is not a
   thing (fields are not in method sets), so `ErrBreaksInterface` is never
   returned. Removing a field used in a struct tag based mapping (sqlc,
   json) is invisible to this tool; only Go uses count.
9. The stage 9 rules apply: a broken package that may use the field is an
   error with `ErrBrokenPackage` unless the package cannot see the field.

---

## cmd/mvc

A new action in the `refactor` group:

```
mvc refactor remove-field -root DIR [-pkg P]... [-plan] [-no-build] [-strict] [-json] TYPE.FIELD
```

10. `TYPE.FIELD` is `import/path.Type.Field`; exactly one argument.
11. `-plan` calls `PlanRemoveField` and prints one line per use:
    `FILE:LINE:COL<TAB>ACTION<TAB>REASON<TAB>CONTEXT` with an empty REASON
    column for deletions. Exit 1 when any use is kept, 0 otherwise. With
    `-json` the `refactor.FieldRemoval`.
12. Without `-plan` the action calls `RemoveField`. On success it prints
    the written files one per line (exit 0), with `-json` the
    `refactor.FieldRemoval`. On `ErrFieldRead` it prints the kept uses in
    the `-plan` line format on stdout (with `-json` the full
    `refactor.FieldRemoval` instead), the error on stderr as `mvc: ...`,
    exit 1. Any other error exits 2 as the other refactor actions do.

## Out of scope

Replacing reads with a value, removing a field that is read, embedded
fields, fields of local or anonymous structs, and struct tag consumers.
