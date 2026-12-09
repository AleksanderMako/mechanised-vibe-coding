# Stage 14: enclosing declarations in references

A follow-up to `symbols` (stage 3, stage 10). A reference list is acted on
function by function: "which functions use this field" is the question
when a field is added beside another, and a flat list sorted by line makes
the agent regroup it by hand. Every reference now says which top level
declaration holds it, and the `refs` action can group by it.

No existing exported signature changes. `symbols.Reference` gains one
field; `refs` gains one flag.

---

## Definitions

- The **enclosing declaration** of a reference is the top level
  declaration whose source span contains the identifier: `Name` for a
  function, `Type.Method` for a method with the receiver's base type name
  (pointer and type parameters stripped), `Name` for the variable,
  constant or type whose declaration holds the reference (the first name
  of a multi name spec; the `var` block's spec, not the block), and the
  empty string for a reference outside every declaration (an import path
  cannot reference a symbol, so this happens only for build constraints and
  does not occur in practice). A reference inside a function literal is
  enclosed by the top level declaration holding the literal.

## Exported API additions

```go
package symbols

type Reference struct {
	// ... existing fields unchanged ...
	Enclosing string // the top level declaration holding the reference: "Name" or "Type.Method"; "" at file scope
}
```

## Behaviour

Stage 3, 9 and 10 rules stay as they are.

1. `Enclosing` is set on every reference `References` and `ReferencesTo`
   return, as defined. A reference in a method of a generic type reports
   `Type.Method` without type parameters. A reference inside the receiver,
   parameter or result list of a function declaration is enclosed by that
   function. A reference inside a type declaration (`type T struct{ f
   pkg.X }`) is enclosed by `T`. A reference in the initialiser of a
   package level `var x = pkg.F()` is enclosed by `x`; in a grouped spec
   `var a, b = pkg.F(), pkg.G()` both are enclosed by `a`.
2. `Enclosing` takes no part in sorting or deduplication.

---

## cmd/mvc

The `refs` action gains a flag:

```
mvc symbols refs -root DIR [-pkg P]... [-no-tests] [-no-generated] [-strict] [-group] [-json] SYMBOL...
```

3. Without `-group` the text output is as stage 10 rule 37, unchanged, so
   existing callers see no difference.
4. With `-group` the text output is one block per run of neighbouring
   references in the sorted list that share `Package`, `File` and
   `Enclosing` (two `init` functions in different files are two blocks;
   two in one file with no other reference between them are not told
   apart), in list order: a header
   `PACKAGE<TAB>ENCLOSING<TAB>COUNT` (`ENCLOSING` is `-` when empty), then
   each reference of that declaration indented by one tab in the stage 10
   line format, then one empty line between blocks and none after the
   last. References of one declaration are contiguous in the sorted list
   only when the declaration is contiguous in the file, which it always
   is, so no re-sorting happens.
5. `-json` prints the `[]symbols.Reference` with `Enclosing` present on
   every element, `-group` ignored.
6. The action help names `-group`.

## Out of scope

Grouping by file or package (sorting gives that), counting per declaration
in JSON, and enclosing information for `impls` and `tags`.
