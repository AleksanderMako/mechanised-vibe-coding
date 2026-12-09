package refactor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/AleksanderMako/mechanised-vibe-coding/symbols"
)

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
func (r FieldRemoval) Kept() []FieldUse {
	var kept []FieldUse
	for _, use := range r.Uses {
		if use.Action == actionKeep {
			kept = append(kept, use)
		}
	}
	return kept
}

// ErrFieldRead is wrapped when a use keeps the field alive.
var ErrFieldRead = errors.New("the field is still read")

// PlanRemoveField lists what RemoveField would do, writing nothing.
func PlanRemoveField(ctx context.Context, root string, field symbols.Symbol, opts Options) (FieldRemoval, error) {
	plan, err := planFieldRemoval(ctx, root, field, opts)
	if err != nil {
		return FieldRemoval{}, err
	}
	return FieldRemoval{Uses: plan.publicUses()}, nil
}

// RemoveField deletes the field and every write to it, or fails with
// ErrFieldRead when any use is kept, writing nothing.
func RemoveField(ctx context.Context, root string, field symbols.Symbol, opts Options) (FieldRemoval, error) {
	plan, err := planFieldRemoval(ctx, root, field, opts)
	if err != nil {
		return FieldRemoval{}, err
	}
	result := FieldRemoval{Uses: plan.publicUses()}
	if kept := result.Kept(); len(kept) > 0 {
		listed := make([]string, len(kept))
		for index, use := range kept {
			listed[index] = fmt.Sprintf("%s:%d:%d (%s)", use.File, use.Line, use.Column, use.Reason)
		}
		return result, fmt.Errorf("refactor: remove %s: %w: %s", field, ErrFieldRead, strings.Join(listed, "; "))
	}
	edits, err := plan.deletions()
	if err != nil {
		return result, err
	}
	changes, err := buildChanges(edits)
	if err != nil {
		return result, err
	}
	written, err := commit(ctx, plan.work.root, changes, opts)
	result.Written = written
	return result, err
}

// The actions and reasons of a field use, as the contract spells them.
const (
	actionDeleteField     = "delete-field"
	actionDeleteElement   = "delete-element"
	actionDeleteStatement = "delete-statement"
	actionKeep            = "keep"

	reasonRead   = "read"
	reasonImpure = "impure"
	reasonMulti  = "multi"
)

// fieldPlan is the field being removed and every use found, with what to delete for each.
type fieldPlan struct {
	work *workspace
	uses []plannedUse
}

// plannedUse is a FieldUse together with the syntax a deletion removes.
type plannedUse struct {
	FieldUse
	file *ast.File
	node ast.Node // the *ast.Field, the literal element or the statement to delete; nil for keep
	// lit and index locate a literal element for the comma handling of rule 4.
	lit   *ast.CompositeLit
	index int
	// removedName is the declaring identifier, of which only the name goes when the field node names several (rule 3).
	removedName *ast.Ident
}

// publicUses returns the uses without the syntax.
func (p *fieldPlan) publicUses() []FieldUse {
	result := make([]FieldUse, len(p.uses))
	for index, use := range p.uses {
		result[index] = use.FieldUse
	}
	return result
}

// planFieldRemoval loads the module, resolves the field and classifies every use.
func planFieldRemoval(ctx context.Context, root string, field symbols.Symbol, opts Options) (*fieldPlan, error) {
	if _, err := checkRoot(root); err != nil {
		return nil, err
	}
	work, err := load(ctx, root, opts, []string{field.Package}, "")
	if err != nil {
		return nil, err
	}
	object, err := work.resolve(field)
	if err != nil {
		return nil, err
	}
	variable, isVar := object.(*types.Var)
	if !isVar || !variable.IsField() {
		return nil, fmt.Errorf("refactor: %s is not a struct field: %w", field, ErrUnsupportedUse)
	}
	if variable.Embedded() {
		return nil, fmt.Errorf("refactor: %s is an embedded field: %w", field, ErrUnsupportedUse)
	}
	declared, found := work.findDeclaration(variable)
	if !found {
		return nil, fmt.Errorf("refactor: %s is not declared in the loaded packages", field)
	}
	fieldNode, isTopLevel := topLevelStructField(declared.path)
	if !isTopLevel {
		return nil, fmt.Errorf("refactor: %s is not a field of a struct type declared at package level: %w", field, ErrUnsupportedUse)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	finder := &useFinder{
		work:   work,
		field:  field,
		target: work.keyOf(variable),
		seen:   map[referencePosition]bool{},
		lines:  map[string][]string{},
	}
	declarationUse, err := finder.declarationUse(declared, fieldNode)
	if err != nil {
		return nil, err
	}
	finder.uses = append(finder.uses, declarationUse)
	for _, pkg := range work.packages {
		for _, file := range pkg.Syntax {
			if err := finder.scanFile(pkg, file); err != nil {
				return nil, err
			}
		}
	}
	slices.SortFunc(finder.uses, func(a, b plannedUse) int {
		return cmp.Or(
			cmp.Compare(a.Package, b.Package),
			cmp.Compare(a.File, b.File),
			cmp.Compare(a.Line, b.Line),
			cmp.Compare(a.Column, b.Column),
		)
	})
	return &fieldPlan{work: work, uses: finder.uses}, nil
}

// topLevelStructField returns the field node when the declaring path is
// identifier, Field, FieldList, StructType, TypeSpec, GenDecl, File: a field of a package level struct type.
func topLevelStructField(path []ast.Node) (*ast.Field, bool) {
	if len(path) < 7 {
		return nil, false
	}
	field, isField := path[1].(*ast.Field)
	structType, isStruct := path[3].(*ast.StructType)
	typeSpec, isTypeSpec := path[4].(*ast.TypeSpec)
	_, isGenDecl := path[5].(*ast.GenDecl)
	_, isFile := path[6].(*ast.File)
	if !isField || !isStruct || !isTypeSpec || !isGenDecl || !isFile || typeSpec.Type != structType {
		return nil, false
	}
	return field, true
}

// referencePosition identifies a use by place so the copies test variants produce are kept once.
type referencePosition struct {
	file   string
	line   int
	column int
}

// useFinder collects the uses of one field across the loaded packages.
type useFinder struct {
	work   *workspace
	field  symbols.Symbol
	target objectKey
	seen   map[referencePosition]bool
	lines  map[string][]string // source lines per file, for Context
	uses   []plannedUse
}

// newUse builds the FieldUse at pos of file in pkg, or reports false when that position was already seen.
func (f *useFinder) newUse(pkg *packages.Package, file *ast.File, pos token.Pos, kind symbols.Kind) (plannedUse, bool, error) {
	position := f.work.fileSet.Position(pos)
	key := referencePosition{file: position.Filename, line: position.Line, column: position.Column}
	if f.seen[key] {
		return plannedUse{}, false, nil
	}
	f.seen[key] = true
	lines, err := f.linesOf(position.Filename)
	if err != nil {
		return plannedUse{}, false, err
	}
	context := ""
	if position.Line >= 1 && position.Line <= len(lines) {
		context = strings.TrimSpace(lines[position.Line-1])
	}
	use := plannedUse{file: file}
	use.Reference = symbols.Reference{
		Package:   pkg.PkgPath,
		File:      position.Filename,
		Line:      position.Line,
		Column:    position.Column,
		Kind:      kind,
		Test:      strings.HasSuffix(position.Filename, "_test.go"),
		Context:   context,
		Generated: ast.IsGenerated(file),
		Symbol:    f.field,
	}
	return use, true, nil
}

// linesOf reads a file once and keeps its lines.
func (f *useFinder) linesOf(path string) ([]string, error) {
	if lines, cached := f.lines[path]; cached {
		return lines, nil
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("refactor: %w", err)
	}
	lines := strings.Split(string(content), "\n")
	f.lines[path] = lines
	return lines, nil
}

// declarationUse is the declaration as a use with action delete-field.
func (f *useFinder) declarationUse(declared *declaration, fieldNode *ast.Field) (plannedUse, error) {
	use, _, err := f.newUse(declared.pkg, declared.file, declared.ident.Pos(), symbols.KindValue)
	if err != nil {
		return plannedUse{}, err
	}
	use.Action = actionDeleteField
	use.node = fieldNode
	use.removedName = declared.ident
	return use, nil
}

// scanFile adds the uses of the field in one file: identifiers resolving to it and unkeyed literal elements.
func (f *useFinder) scanFile(pkg *packages.Package, file *ast.File) error {
	var scanErr error
	var stack []ast.Node
	ast.Inspect(file, func(node ast.Node) bool {
		if scanErr != nil {
			return false
		}
		if node == nil {
			stack = stack[:len(stack)-1]
			return false
		}
		switch typed := node.(type) {
		case *ast.Ident:
			if typed.Name == f.target.name {
				if used := pkg.TypesInfo.Uses[typed]; used != nil && f.work.keyOf(used) == f.target {
					scanErr = f.addIdentUse(pkg, file, typed, stack)
				}
			}
		case *ast.CompositeLit:
			scanErr = f.addUnkeyedUse(pkg, file, typed)
		}
		stack = append(stack, node)
		return true
	})
	return scanErr
}

// addIdentUse classifies an identifier using the field; parents holds the enclosing nodes, innermost last.
func (f *useFinder) addIdentUse(pkg *packages.Package, file *ast.File, ident *ast.Ident, parents []ast.Node) error {
	kind := symbols.KindValue
	index := len(parents) - 1
	var selector *ast.SelectorExpr
	if index >= 0 {
		if typed, isSelector := parents[index].(*ast.SelectorExpr); isSelector && typed.Sel == ident {
			selector = typed
			// symbols counts x.Field(...) on a function typed field as a call.
			if index >= 1 {
				if call, isCall := parents[index-1].(*ast.CallExpr); isCall && call.Fun == ast.Expr(selector) {
					kind = symbols.KindCall
				}
			}
		}
	}
	use, isNew, err := f.newUse(pkg, file, ident.Pos(), kind)
	if err != nil || !isNew {
		return err
	}
	use.Action, use.Reason = actionKeep, reasonRead
	info := pkg.TypesInfo
	switch {
	case index >= 1 && isKeyOf(parents[index], ident):
		literal, isLiteral := parents[index-1].(*ast.CompositeLit)
		pair := parents[index].(*ast.KeyValueExpr)
		if isLiteral {
			use.lit, use.index = literal, slices.Index(literal.Elts, ast.Expr(pair))
			if isPure(info, pair.Value) {
				use.Action, use.Reason, use.node = actionDeleteElement, "", pair
			} else {
				use.Reason = reasonImpure
			}
		}
	case selector != nil:
		f.classifyWrite(&use, info, selector, parents[:index])
	}
	f.uses = append(f.uses, use)
	return nil
}

// isKeyOf reports whether parent is a key value pair keyed by ident.
func isKeyOf(parent ast.Node, ident *ast.Ident) bool {
	pair, isPair := parent.(*ast.KeyValueExpr)
	return isPair && pair.Key == ast.Expr(ident)
}

// classifyWrite turns a selector use into a statement deletion when it is the only target of an assignment.
func (f *useFinder) classifyWrite(use *plannedUse, info *types.Info, selector *ast.SelectorExpr, parents []ast.Node) {
	var node ast.Expr = selector
	index := len(parents) - 1
	for index >= 0 {
		paren, isParen := parents[index].(*ast.ParenExpr)
		if !isParen || paren.X != node {
			break
		}
		node = paren
		index--
	}
	if index < 0 {
		return
	}
	switch statement := parents[index].(type) {
	case *ast.AssignStmt:
		if !slices.Contains(statement.Lhs, node) {
			return
		}
		if len(statement.Lhs) != 1 || len(statement.Rhs) != 1 {
			use.Reason = reasonMulti
			return
		}
		if !isPure(info, statement.Rhs[0]) || !isPure(info, selector.X) {
			use.Reason = reasonImpure
			return
		}
		use.Action, use.Reason, use.node = actionDeleteStatement, "", statement
	case *ast.IncDecStmt:
		if statement.X != node {
			return
		}
		if !isPure(info, selector.X) {
			use.Reason = reasonImpure
			return
		}
		use.Action, use.Reason, use.node = actionDeleteStatement, "", statement
	}
}

// addUnkeyedUse adds the element at the field's index of an unkeyed literal of the declaring struct.
func (f *useFinder) addUnkeyedUse(pkg *packages.Package, file *ast.File, literal *ast.CompositeLit) error {
	if len(literal.Elts) == 0 {
		return nil
	}
	if _, isKeyed := literal.Elts[0].(*ast.KeyValueExpr); isKeyed {
		return nil
	}
	literalType := pkg.TypesInfo.TypeOf(literal)
	if literalType == nil {
		return nil
	}
	// An elided &T{...} inside a slice of *T is recorded with the pointer type.
	if pointer, isPointer := types.Unalias(literalType).(*types.Pointer); isPointer {
		literalType = pointer.Elem()
	}
	structType, isStruct := types.Unalias(literalType).Underlying().(*types.Struct)
	if !isStruct {
		return nil
	}
	for index := range min(structType.NumFields(), len(literal.Elts)) {
		member := structType.Field(index)
		if member.Name() != f.target.name || f.work.keyOf(member) != f.target {
			continue
		}
		element := literal.Elts[index]
		use, isNew, err := f.newUse(pkg, file, element.Pos(), symbols.KindValue)
		if err != nil || !isNew {
			return err
		}
		use.lit, use.index = literal, index
		if isPure(pkg.TypesInfo, element) {
			use.Action, use.node = actionDeleteElement, element
		} else {
			use.Action, use.Reason = actionKeep, reasonImpure
		}
		f.uses = append(f.uses, use)
	}
	return nil
}

// isPure reports whether expression has no call other than a conversion, no channel receive and no function literal.
func isPure(info *types.Info, expression ast.Expr) bool {
	pure := true
	ast.Inspect(expression, func(node ast.Node) bool {
		if !pure {
			return false
		}
		switch typed := node.(type) {
		case *ast.CallExpr:
			if value, recorded := info.Types[typed.Fun]; !recorded || !value.IsType() {
				pure = false
			}
		case *ast.UnaryExpr:
			if typed.Op == token.ARROW {
				pure = false
			}
		case *ast.FuncLit:
			pure = false
		}
		return pure
	})
	return pure
}
