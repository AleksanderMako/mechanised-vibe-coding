package refactor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"

	"golang.org/x/tools/go/ast/astutil"
	"golang.org/x/tools/go/packages"

	"github.com/AleksanderMako/mechanised-vibe-coding/symbols"
)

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
func AddParameter(ctx context.Context, root string, fn symbols.Symbol, param Parameter, index int, opts Options) ([]string, error) {
	return addParameter(ctx, root, fn, param, index, opts)
}

// RemoveParameter removes the parameter named name, which the body must
// not use, and drops its argument at every call site.
func RemoveParameter(ctx context.Context, root string, fn symbols.Symbol, name string, opts Options) ([]string, error) {
	return removeParameter(ctx, root, fn, name, opts)
}

// signatureTarget is the function whose parameter list changes, with its declaration.
type signatureTarget struct {
	work      *workspace
	symbol    symbols.Symbol
	function  *types.Func
	signature *types.Signature
	declared  *declaration
	funcDecl  *ast.FuncDecl
}

// signatureCall is one call of the target function.
type signatureCall struct {
	pkg      *packages.Package
	file     *ast.File
	call     *ast.CallExpr
	position token.Position
	offset   int // 1 for a method expression call T.M(recv, args), whose first argument is the receiver
}

// loadSignatureTarget loads the module and resolves fn to a declared, non generic function or method (rule 1).
func loadSignatureTarget(ctx context.Context, root string, fn symbols.Symbol, opts Options) (*signatureTarget, error) {
	work, err := load(ctx, root, opts, []string{fn.Package}, "")
	if err != nil {
		return nil, err
	}
	object, err := work.resolve(fn)
	if err != nil {
		return nil, err
	}
	function, isFunc := object.(*types.Func)
	if !isFunc {
		return nil, fmt.Errorf("refactor: %s is not a function or method: %w", fn, ErrUnsupportedUse)
	}
	signature := function.Type().(*types.Signature)
	if signature.TypeParams().Len() > 0 || signature.RecvTypeParams().Len() > 0 {
		return nil, fmt.Errorf("refactor: %s is generic: %w", fn, ErrUnsupportedUse)
	}
	declared, found := work.findDeclaration(function)
	if !found {
		return nil, fmt.Errorf("refactor: %s is not declared in the loaded packages: %w", fn, ErrUnsupportedUse)
	}
	funcDecl, isFuncDecl := declared.path[1].(*ast.FuncDecl)
	if !isFuncDecl {
		return nil, fmt.Errorf("refactor: %s is an interface method: %w", fn, ErrUnsupportedUse)
	}
	return &signatureTarget{work: work, symbol: fn, function: function, signature: signature, declared: declared, funcDecl: funcDecl}, nil
}

// checkInterfaces wraps ErrBreaksInterface when a method's type satisfies a used interface through it (rule 3).
func (t *signatureTarget) checkInterfaces() error {
	receiver := t.signature.Recv()
	if receiver == nil {
		return nil
	}
	receiverType := receiver.Type()
	if pointer, isPointer := receiverType.(*types.Pointer); isPointer {
		receiverType = pointer.Elem()
	}
	named, isNamed := types.Unalias(receiverType).(*types.Named)
	if !isNamed {
		return nil
	}
	if iface, breaks := t.work.brokenInterface(named.Obj(), t.function.Name()); breaks {
		return fmt.Errorf("refactor: %s satisfies %s through %s: %w", named.Obj().Name(), iface, t.function.Name(), ErrBreaksInterface)
	}
	return nil
}

// callProblem is a use of the function that is not a rewritable call (rule 2).
type callProblem struct {
	position token.Position
	message  string
}

// calls finds every call site of the function, sorted by position, and rejects value uses
// and calls whose only argument is a multi value call, naming the first one (rule 2).
func (t *signatureTarget) calls() ([]signatureCall, error) {
	work := t.work
	key := work.keyOf(t.function)
	seen := map[editKey]bool{}
	var sites []signatureCall
	var problems []callProblem
	for _, pkg := range work.packages {
		for ident, used := range pkg.TypesInfo.Uses {
			if ident.Name != t.function.Name() || work.keyOf(used) != key {
				continue
			}
			position := work.fileSet.Position(ident.Pos())
			useKey := editKey{file: position.Filename, start: position.Offset}
			if seen[useKey] {
				continue
			}
			seen[useKey] = true
			file := work.fileOf(pkg, ident.Pos())
			if file == nil {
				continue
			}
			path, _ := astutil.PathEnclosingInterval(file, ident.Pos(), ident.End())
			call, offset := callOfUse(pkg.TypesInfo, path)
			if call == nil {
				problems = append(problems, callProblem{position, "value use at " + position.String()})
				continue
			}
			callPosition := work.fileSet.Position(call.Pos())
			if len(call.Args) == 1 && call.Ellipsis == token.NoPos {
				if _, isTuple := pkg.TypesInfo.TypeOf(call.Args[0]).(*types.Tuple); isTuple {
					problems = append(problems, callProblem{callPosition, "call with a multi value argument at " + callPosition.String()})
					continue
				}
			}
			sites = append(sites, signatureCall{pkg: pkg, file: file, call: call, position: callPosition, offset: offset})
		}
	}
	if len(problems) > 0 {
		slices.SortFunc(problems, func(a, b callProblem) int { return comparePositions(a.position, b.position) })
		return nil, fmt.Errorf("refactor: %s: %s: %w", t.symbol, problems[0].message, ErrUnsupportedUse)
	}
	slices.SortFunc(sites, func(a, b signatureCall) int { return comparePositions(a.position, b.position) })
	return sites, nil
}

// comparePositions orders positions by file, then offset.
func comparePositions(a, b token.Position) int {
	return cmp.Or(cmp.Compare(a.Filename, b.Filename), cmp.Compare(a.Offset, b.Offset))
}

// callOfUse returns the call whose callee is the identifier path[0] (through a selector and
// parentheses), with the argument offset of a method expression call; nil for a value use.
func callOfUse(info *types.Info, path []ast.Node) (*ast.CallExpr, int) {
	ident := path[0].(*ast.Ident)
	var callee ast.Expr = ident
	offset := 0
	index := 1
	if index < len(path) {
		if selector, isSelector := path[index].(*ast.SelectorExpr); isSelector && selector.Sel == ident {
			callee = selector
			index++
			if selection := info.Selections[selector]; selection != nil && selection.Kind() == types.MethodExpr {
				offset = 1
			}
		}
	}
	for index < len(path) {
		paren, isParen := path[index].(*ast.ParenExpr)
		if !isParen || paren.X != callee {
			break
		}
		callee = paren
		index++
	}
	if index < len(path) {
		if call, isCall := path[index].(*ast.CallExpr); isCall && call.Fun == callee {
			return call, offset
		}
	}
	return nil, 0
}

// flatParameters lists the parameter identifiers in order; nil entries stand for unnamed parameters.
func flatParameters(list *ast.FieldList) []*ast.Ident {
	var result []*ast.Ident
	for _, field := range list.List {
		if len(field.Names) == 0 {
			result = append(result, nil)
			continue
		}
		result = append(result, field.Names...)
	}
	return result
}
