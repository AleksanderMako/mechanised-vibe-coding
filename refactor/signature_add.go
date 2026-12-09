package refactor

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"slices"

	"github.com/AleksanderMako/mechanised-vibe-coding/symbols"
)

// defaultName is a package identifier in the default text that another package must qualify (rule 7).
type defaultName struct {
	start, end int          // byte range in the default text: the identifier, or "pkg." for an imported package
	object     types.Object // package level object of the function's package; nil for an imported package
	imported   *types.Package
}

// addParameter implements AddParameter.
func addParameter(ctx context.Context, root string, fn symbols.Symbol, param Parameter, index int, opts Options) ([]string, error) {
	if _, err := checkRoot(root); err != nil {
		return nil, err
	}
	if !token.IsIdentifier(param.Name) {
		return nil, fmt.Errorf("refactor: parameter name %q: %w", param.Name, ErrBadName)
	}
	typeExpr, err := parser.ParseExpr(param.Type)
	if err != nil {
		return nil, fmt.Errorf("refactor: parameter type %q: %v", param.Type, err)
	}
	if !isTypeForm(typeExpr) {
		return nil, fmt.Errorf("refactor: parameter type %q is not a type expression", param.Type)
	}
	if param.Default == "" {
		return nil, fmt.Errorf("refactor: the default of parameter %s is empty", param.Name)
	}
	if _, err := parser.ParseExpr(param.Default); err != nil {
		return nil, fmt.Errorf("refactor: default %q: %v", param.Default, err)
	}

	target, err := loadSignatureTarget(ctx, root, fn, opts)
	if err != nil {
		return nil, err
	}
	params := target.funcDecl.Type.Params
	count := target.signature.Params().Len()
	if index < -1 || index > count {
		return nil, fmt.Errorf("refactor: index %d is outside -1..%d for %s", index, count, fn)
	}
	if index == -1 {
		index = count
	}
	// The variadic parameter must stay last.
	if index == count && target.signature.Variadic() {
		index = count - 1
	}
	if count > 0 && slices.Contains(flatParameters(params), nil) {
		return nil, fmt.Errorf("refactor: %s has unnamed parameters, a named one cannot join them", fn)
	}
	if err := checkAddConflict(target, param.Name); err != nil {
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
	declaringFile := fileNameOf(work.fileSet, target.funcDecl.Pos())
	content, err := os.ReadFile(declaringFile)
	if err != nil {
		return nil, fmt.Errorf("refactor: %w", err)
	}
	edits := newEditSet(work.fileSet)
	start, end, text := parameterInsertion(work.fileSet, content, params, index, param.Name+" "+param.Type)
	edits.replaceOffsets(declaringFile, start, end, text)

	names, err := packageNamesIn(target, param.Default)
	if err != nil {
		return nil, err
	}
	functionPackage := target.function.Pkg()
	for _, site := range sites {
		argument := param.Default
		if site.pkg.PkgPath != functionPackage.Path() {
			argument, err = qualifiedDefault(edits, site, param.Default, names, functionPackage)
			if err != nil {
				return nil, fmt.Errorf("refactor: %s: %w", fn, err)
			}
		}
		insertArgument(edits, site, index+site.offset, argument)
	}
	changes, err := buildChanges(edits)
	if err != nil {
		return nil, err
	}
	return commit(ctx, work.root, changes, opts)
}

// checkAddConflict wraps ErrConflict when name is already declared in the function's scope
// (parameters, results, receiver, top level locals of the body) or when the body uses an
// outer declaration of that name the new parameter would shadow (rule 5).
func checkAddConflict(target *signatureTarget, name string) error {
	if name == "_" {
		return nil
	}
	info := target.declared.pkg.TypesInfo
	if scope := info.Scopes[target.funcDecl.Type]; scope != nil && scope.Lookup(name) != nil {
		return fmt.Errorf("refactor: %s already declares %s: %w", target.symbol, name, ErrConflict)
	}
	if target.funcDecl.Body == nil {
		return nil
	}
	packageScope := target.function.Pkg().Scope()
	var conflict error
	ast.Inspect(target.funcDecl.Body, func(node ast.Node) bool {
		ident, isIdent := node.(*ast.Ident)
		if !isIdent || conflict != nil || ident.Name != name {
			return conflict == nil
		}
		used := info.Uses[ident]
		if used == nil || used.Parent() == nil {
			return true
		}
		parent := used.Parent()
		// Package, file (imports) and universe scope are the declarations outside the function.
		if parent == types.Universe || parent == packageScope || parent.Parent() == packageScope {
			conflict = fmt.Errorf("refactor: the body of %s uses %s at %s, which the parameter would shadow: %w",
				target.symbol, name, target.work.fileSet.Position(ident.Pos()), ErrConflict)
		}
		return conflict == nil
	})
	return conflict
}

// isTypeForm reports whether expr has the shape of a type expression.
func isTypeForm(expr ast.Expr) bool {
	switch typed := expr.(type) {
	case *ast.Ident:
		return true
	case *ast.SelectorExpr:
		_, isIdent := typed.X.(*ast.Ident)
		return isIdent
	case *ast.StarExpr:
		return isTypeForm(typed.X)
	case *ast.ParenExpr:
		return isTypeForm(typed.X)
	case *ast.ArrayType:
		if _, isEllipsis := typed.Len.(*ast.Ellipsis); isEllipsis {
			return false
		}
		return isTypeForm(typed.Elt)
	case *ast.MapType:
		return isTypeForm(typed.Key) && isTypeForm(typed.Value)
	case *ast.ChanType:
		return isTypeForm(typed.Value)
	case *ast.FuncType, *ast.InterfaceType, *ast.StructType:
		return true
	case *ast.IndexExpr:
		return isTypeForm(typed.X) && isTypeForm(typed.Index)
	case *ast.IndexListExpr:
		if !isTypeForm(typed.X) {
			return false
		}
		for _, index := range typed.Indices {
			if !isTypeForm(index) {
				return false
			}
		}
		return true
	}
	return false
}

// parameterInsertion returns the byte range of the declaring file to replace, and its text,
// to put "name Type" at index; inside a group like "a, b int" the group is split (rule 8).
func parameterInsertion(fileSet *token.FileSet, content []byte, params *ast.FieldList, index int, parameter string) (int, int, string) {
	if len(params.List) == 0 {
		at := offsetOf(fileSet, params.Opening) + 1
		return at, at, parameter
	}
	counter := 0
	for _, field := range params.List {
		if index == counter {
			at := offsetOf(fileSet, field.Pos())
			return at, at, parameter + ", "
		}
		if index < counter+len(field.Names) {
			split := index - counter
			typeText := string(content[offsetOf(fileSet, field.Type.Pos()):offsetOf(fileSet, field.Type.End())])
			return offsetOf(fileSet, field.Names[split-1].End()), offsetOf(fileSet, field.Names[split].Pos()),
				" " + typeText + ", " + parameter + ", "
		}
		counter += max(len(field.Names), 1)
	}
	at := offsetOf(fileSet, params.List[len(params.List)-1].End())
	return at, at, ", " + parameter
}

// insertArgument puts argument at argument position index of the call (rule 9); a variadic
// spread at that position stays after it.
func insertArgument(edits *editSet, site signatureCall, index int, argument string) {
	call := site.call
	switch {
	case index < len(call.Args):
		at := call.Args[index].Pos()
		edits.replace(at, at, argument+", ")
	case len(call.Args) == 0:
		at := call.Lparen + 1
		edits.replace(at, at, argument)
	default:
		at := call.Args[len(call.Args)-1].End()
		edits.replace(at, at, ", "+argument)
	}
}

// packageNamesIn finds the package identifiers of the default text by type checking it in the
// file scope of the function's declaration, so universe names, fields and methods are left alone.
func packageNamesIn(target *signatureTarget, text string) ([]defaultName, error) {
	work := target.work
	expr, err := parser.ParseExprFrom(work.fileSet, "", text, 0)
	if err != nil {
		return nil, fmt.Errorf("refactor: default %q: %v", text, err)
	}
	base := work.fileSet.File(expr.Pos()).Base()
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}}
	// A default the checker rejects is still written; the final build reports it.
	_ = types.CheckExpr(work.fileSet, target.declared.pkg.Types, target.declared.file.Name.Pos(), expr, info)
	functionPath := target.function.Pkg().Path()
	var names []defaultName
	ast.Inspect(expr, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.SelectorExpr:
			if ident, isIdent := typed.X.(*ast.Ident); isIdent {
				if pkgName, isPkgName := info.Uses[ident].(*types.PkgName); isPkgName {
					names = append(names, defaultName{start: int(ident.Pos()) - base, end: int(typed.Sel.Pos()) - base, imported: pkgName.Imported()})
					return false
				}
			}
		case *ast.Ident:
			used := info.Uses[typed]
			if used != nil && used.Pkg() != nil && used.Pkg().Path() == functionPath && isPackageLevel(used) {
				names = append(names, defaultName{start: int(typed.Pos()) - base, end: int(typed.End()) - base, object: used})
			}
		}
		return true
	})
	return names, nil
}

// qualifiedDefault rewrites the package identifiers of the default for a call site in another
// package, adding imports to its file; an unexported one wraps ErrUnsupportedUse.
func qualifiedDefault(edits *editSet, site signatureCall, text string, names []defaultName, functionPackage *types.Package) (string, error) {
	var replacements []textEdit
	for _, name := range names {
		if name.imported != nil {
			qualifier := ""
			if name.imported.Path() != site.pkg.PkgPath {
				qualifier = qualifierFor(edits, site.pkg, site.file, name.imported.Path(), name.imported.Name())
			}
			replacements = append(replacements, textEdit{start: name.start, end: name.end, text: qualifier})
			continue
		}
		if !name.object.Exported() {
			return "", fmt.Errorf("default names unexported %s, which the call at %s in package %s cannot reach: %w",
				name.object.Name(), site.position, site.pkg.PkgPath, ErrUnsupportedUse)
		}
		qualifier := qualifierFor(edits, site.pkg, site.file, functionPackage.Path(), functionPackage.Name())
		replacements = append(replacements, textEdit{start: name.start, end: name.end, text: qualifier + name.object.Name()})
	}
	rewritten, err := applyEdits("default", []byte(text), replacements)
	if err != nil {
		return "", err
	}
	return string(rewritten), nil
}
