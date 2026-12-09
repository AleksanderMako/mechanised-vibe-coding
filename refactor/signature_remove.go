package refactor

import (
	"context"
	"fmt"
	"go/ast"
	"go/token"
	"strings"

	"github.com/AleksanderMako/mechanised-vibe-coding/symbols"
)

// removeParameter implements RemoveParameter.
func removeParameter(ctx context.Context, root string, fn symbols.Symbol, name string, opts Options) ([]string, error) {
	if _, err := checkRoot(root); err != nil {
		return nil, err
	}
	target, err := loadSignatureTarget(ctx, root, fn, opts)
	if err != nil {
		return nil, err
	}
	params := target.funcDecl.Type.Params
	index, err := parameterIndex(fn, flatParameters(params), name)
	if err != nil {
		return nil, err
	}
	if err := checkParameterUnused(target, flatParameters(params)[index]); err != nil {
		return nil, err
	}
	if err := target.checkInterfaces(); err != nil {
		return nil, err
	}
	sites, err := target.calls()
	if err != nil {
		return nil, err
	}

	work := target.work
	variadic := target.signature.Variadic() && index == target.signature.Params().Len()-1
	edits := newEditSet(work.fileSet)
	removeParameterAt(edits, params, index)
	for _, site := range sites {
		if err := dropArguments(edits, site, index+site.offset, variadic); err != nil {
			return nil, fmt.Errorf("refactor: %s: %w", fn, err)
		}
	}
	changes, err := buildChanges(edits)
	if err != nil {
		return nil, err
	}
	return commit(ctx, work.root, changes, opts)
}

// parameterIndex finds the position of the parameter called name (rule 10).
func parameterIndex(fn symbols.Symbol, params []*ast.Ident, name string) (int, error) {
	var names []string
	found := -1
	matches := 0
	for index, ident := range params {
		if ident == nil {
			continue
		}
		names = append(names, ident.Name)
		if ident.Name == name {
			found = index
			matches++
		}
	}
	if matches > 1 {
		return 0, fmt.Errorf("refactor: %s has %d parameters named %s; remove by position is not supported", fn, matches, name)
	}
	if found < 0 {
		return 0, fmt.Errorf("refactor: %s has no parameter %q; its parameters are: %s", fn, name, strings.Join(names, ", "))
	}
	return found, nil
}

// checkParameterUnused wraps ErrParameterUsed when any identifier of the body denotes the parameter (rule 11).
func checkParameterUnused(target *signatureTarget, param *ast.Ident) error {
	info := target.declared.pkg.TypesInfo
	object := info.Defs[param]
	if object == nil || target.funcDecl.Body == nil {
		return nil
	}
	var usedErr error
	ast.Inspect(target.funcDecl.Body, func(node ast.Node) bool {
		if ident, isIdent := node.(*ast.Ident); isIdent && usedErr == nil && info.Uses[ident] == object {
			usedErr = fmt.Errorf("refactor: %s: parameter %s used at %s: %w",
				target.symbol, ident.Name, target.work.fileSet.Position(ident.Pos()), ErrParameterUsed)
		}
		return usedErr == nil
	})
	return usedErr
}

// removeParameterAt deletes parameter index from the declaration; the last name of a group
// takes the type with it (rule 12).
func removeParameterAt(edits *editSet, params *ast.FieldList, index int) {
	counter := 0
	for fieldIndex, field := range params.List {
		if index >= counter+len(field.Names) {
			counter += len(field.Names)
			continue
		}
		if len(field.Names) > 1 {
			nameIndex := index - counter
			names := field.Names
			if nameIndex < len(names)-1 {
				edits.replace(names[nameIndex].Pos(), names[nameIndex+1].Pos(), "")
			} else {
				edits.replace(names[nameIndex-1].End(), names[nameIndex].End(), "")
			}
			return
		}
		nodes := make([]ast.Node, len(params.List))
		for position, each := range params.List {
			nodes[position] = each
		}
		start, end := listElementRange(nodes, fieldIndex, params.Opening, params.Closing)
		edits.replace(start, end, "")
		return
	}
}

// listElementRange is element index of a comma separated list with the comma that keeps it
// well formed; a sole element takes everything between the brackets, trailing comma included.
func listElementRange(elements []ast.Node, index int, opening, closing token.Pos) (token.Pos, token.Pos) {
	switch {
	case len(elements) == 1:
		return opening + 1, closing
	case index < len(elements)-1:
		return elements[index].Pos(), elements[index+1].Pos()
	default:
		return elements[index-1].End(), elements[index].End()
	}
}

// dropArguments removes the argument at index, or for a variadic parameter every argument
// from index on including a spread; an argument with side effects wraps ErrUnsupportedUse (rule 13).
func dropArguments(edits *editSet, site signatureCall, index int, variadic bool) error {
	call := site.call
	if index >= len(call.Args) {
		return nil
	}
	last := index
	if variadic {
		last = len(call.Args) - 1
	}
	for _, argument := range call.Args[index : last+1] {
		if !isPure(site.pkg.TypesInfo, argument) {
			return fmt.Errorf("argument at %s of the call at %s has side effects: %w",
				edits.fileSet.Position(argument.Pos()), site.position, ErrUnsupportedUse)
		}
	}
	if !variadic {
		nodes := make([]ast.Node, len(call.Args))
		for position, argument := range call.Args {
			nodes[position] = argument
		}
		start, end := listElementRange(nodes, index, call.Lparen, call.Rparen)
		edits.replace(start, end, "")
		return nil
	}
	if index == 0 {
		edits.replace(call.Lparen+1, call.Rparen, "")
		return nil
	}
	end := call.Args[len(call.Args)-1].End()
	if call.Ellipsis.IsValid() {
		end = call.Ellipsis + token.Pos(len("..."))
	}
	edits.replace(call.Args[index-1].End(), end, "")
	return nil
}
