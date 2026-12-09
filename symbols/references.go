package symbols

import (
	"bytes"
	"cmp"
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// referencePosition is the identity used to drop the duplicates test variants produce.
type referencePosition struct {
	file   string
	line   int
	column int
}

// findReferences walks every file of every loaded package for identifiers using one of the
// targets, which map each object key to the symbol its references report.
func findReferences(loaded *loadResult, targets map[objectKey]Symbol, excludeGenerated bool) ([]Reference, error) {
	targetNames := map[string]bool{}
	for key := range targets {
		targetNames[key.name] = true
	}
	seen := map[referencePosition]bool{}
	sourceLines := map[string][][]byte{}
	references := []Reference{}
	for _, pkg := range loaded.packages {
		matches := matchingIdents(loaded, pkg, targets, targetNames)
		if len(matches) == 0 {
			continue
		}
		for _, file := range pkg.Syntax {
			generated := ast.IsGenerated(file)
			if generated && excludeGenerated {
				continue
			}
			fileReferences, err := referencesInFile(loaded, pkg, file, matches, seen, sourceLines)
			if err != nil {
				return nil, err
			}
			for index := range fileReferences {
				fileReferences[index].Generated = generated
			}
			references = append(references, fileReferences...)
		}
	}
	slices.SortFunc(references, func(a, b Reference) int {
		return cmp.Or(
			cmp.Compare(a.Package, b.Package),
			cmp.Compare(a.File, b.File),
			cmp.Compare(a.Line, b.Line),
			cmp.Compare(a.Column, b.Column),
		)
	})
	return references, nil
}

// matchedUse is an identifier that uses a target: the object it resolves to and the symbol to report.
type matchedUse struct {
	object types.Object
	symbol Symbol
}

// matchingIdents returns the identifiers of pkg that use one of the target objects.
// Uses never holds a declaring identifier, so declarations are left out by construction.
func matchingIdents(loaded *loadResult, pkg *packages.Package, targets map[objectKey]Symbol, targetNames map[string]bool) map[*ast.Ident]matchedUse {
	matches := map[*ast.Ident]matchedUse{}
	for ident, object := range pkg.TypesInfo.Uses {
		// Comparing names first skips computing positions for almost every identifier.
		if !targetNames[object.Name()] {
			continue
		}
		if symbol, isTarget := targets[loaded.keyOf(object)]; isTarget {
			matches[ident] = matchedUse{object: object, symbol: symbol}
		}
	}
	return matches
}

// referencesInFile classifies the matching identifiers of one file using their enclosing nodes.
func referencesInFile(loaded *loadResult, pkg *packages.Package, file *ast.File, matches map[*ast.Ident]matchedUse,
	seen map[referencePosition]bool, sourceLines map[string][][]byte) ([]Reference, error) {
	var references []Reference
	var readErr error
	var stack []ast.Node
	ast.Inspect(file, func(node ast.Node) bool {
		if node == nil {
			stack = stack[:len(stack)-1]
			return false
		}
		if ident, isIdent := node.(*ast.Ident); isIdent {
			if use, matched := matches[ident]; matched {
				reference, err := makeReference(loaded, pkg, ident, use, stack, seen, sourceLines)
				if err != nil && readErr == nil {
					readErr = err
				}
				if reference != nil {
					references = append(references, *reference)
				}
			}
		}
		stack = append(stack, node)
		return true
	})
	return references, readErr
}

// makeReference builds the Reference for ident, or returns nil when that position was already reported.
func makeReference(loaded *loadResult, pkg *packages.Package, ident *ast.Ident, use matchedUse, parents []ast.Node,
	seen map[referencePosition]bool, sourceLines map[string][][]byte) (*Reference, error) {
	position := loaded.fileSet.Position(ident.Pos())
	key := referencePosition{file: position.Filename, line: position.Line, column: position.Column}
	if seen[key] {
		return nil, nil
	}
	seen[key] = true
	lines, err := linesOf(position.Filename, sourceLines)
	if err != nil {
		return nil, err
	}
	context := ""
	if position.Line >= 1 && position.Line <= len(lines) {
		context = strings.TrimSpace(string(lines[position.Line-1]))
	}
	return &Reference{
		Package:   pkg.PkgPath,
		File:      position.Filename,
		Line:      position.Line,
		Column:    position.Column,
		Kind:      classify(ident, use.object, parents),
		Test:      strings.HasSuffix(position.Filename, "_test.go"),
		Context:   context,
		Symbol:    use.symbol,
		Enclosing: enclosingName(parents),
	}, nil
}

// enclosingName names the top level declaration among parents, which start at the *ast.File:
// "Name" or "Type.Method" for a function, the spec's (first) name inside a var, const or type
// declaration, and "" anywhere else.
func enclosingName(parents []ast.Node) string {
	if len(parents) < 2 {
		return ""
	}
	switch declaration := parents[1].(type) {
	case *ast.FuncDecl:
		return funcDeclName(declaration)
	case *ast.GenDecl:
		if len(parents) < 3 {
			return ""
		}
		switch spec := parents[2].(type) {
		case *ast.ValueSpec:
			if len(spec.Names) > 0 {
				return spec.Names[0].Name
			}
		case *ast.TypeSpec:
			return spec.Name.Name
		}
	}
	return ""
}

// funcDeclName gives "Name" for a function and "Type.Method" for a method, the receiver's
// base type name stripped of pointer and type parameters.
func funcDeclName(function *ast.FuncDecl) string {
	if function.Recv == nil || len(function.Recv.List) == 0 {
		return function.Name.Name
	}
	receiverType := function.Recv.List[0].Type
	for {
		switch typed := receiverType.(type) {
		case *ast.StarExpr:
			receiverType = typed.X
			continue
		case *ast.ParenExpr:
			receiverType = typed.X
			continue
		case *ast.IndexExpr:
			receiverType = typed.X
			continue
		case *ast.IndexListExpr:
			receiverType = typed.X
			continue
		case *ast.Ident:
			return typed.Name + "." + function.Name.Name
		}
		return function.Name.Name
	}
}

// linesOf reads a file once and keeps its lines for later references in it.
func linesOf(path string, cache map[string][][]byte) ([][]byte, error) {
	if lines, cached := cache[path]; cached {
		return lines, nil
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("symbols: read %s: %w", path, err)
	}
	lines := bytes.Split(content, []byte("\n"))
	cache[path] = lines
	return lines, nil
}

// classify decides the Kind of one use from the nodes enclosing the identifier, innermost last.
func classify(ident *ast.Ident, object types.Object, parents []ast.Node) Kind {
	_, isType := object.(*types.TypeName)
	var node ast.Node = ident
	index := len(parents) - 1
	// Look through x.Name so the selector stands for the identifier.
	if index >= 0 {
		if selector, isSelector := parents[index].(*ast.SelectorExpr); isSelector && selector.Sel == ident {
			node = selector
			index--
		}
	}
	// Look through an explicit instantiation such as F[int] so F[int](x) still counts as a call.
	if index >= 0 && isGeneric(object) && isInstantiationOf(parents[index], node) {
		node = parents[index]
		index--
	}
	if index >= 0 {
		if call, isCall := parents[index].(*ast.CallExpr); isCall && call.Fun == node {
			if isType {
				return KindConversion
			}
			return KindCall
		}
	}
	if isType && isEmbeddedType(node, parents[:index+1]) {
		return KindEmbed
	}
	if isType {
		return KindType
	}
	return KindValue
}

// isGeneric reports whether object is a function or type with type parameters.
func isGeneric(object types.Object) bool {
	switch typed := object.(type) {
	case *types.Func:
		signature, isSignature := typed.Type().(*types.Signature)
		return isSignature && signature.TypeParams().Len() > 0
	case *types.TypeName:
		named, isNamed := typed.Type().(*types.Named)
		return isNamed && named.TypeParams().Len() > 0
	}
	return false
}

// isInstantiationOf reports whether parent is node[...] with node as the indexed expression.
func isInstantiationOf(parent ast.Node, node ast.Node) bool {
	switch typed := parent.(type) {
	case *ast.IndexExpr:
		return typed.X == node
	case *ast.IndexListExpr:
		return typed.X == node
	}
	return false
}

// isEmbeddedType reports whether node, possibly behind * or [...], is the type of a field
// without names in a struct or interface; parents holds the enclosing nodes, innermost last.
func isEmbeddedType(node ast.Node, parents []ast.Node) bool {
	index := len(parents) - 1
	for index >= 0 {
		star, isStar := parents[index].(*ast.StarExpr)
		if isStar && star.X == node {
			node = star
			index--
			continue
		}
		if isInstantiationOf(parents[index], node) {
			node = parents[index]
			index--
			continue
		}
		break
	}
	// The chain must be Field, then FieldList, then a struct or interface type.
	if index < 2 {
		return false
	}
	field, isField := parents[index].(*ast.Field)
	if !isField || len(field.Names) != 0 || field.Type != node {
		return false
	}
	if _, isFieldList := parents[index-1].(*ast.FieldList); !isFieldList {
		return false
	}
	switch parents[index-2].(type) {
	case *ast.StructType, *ast.InterfaceType:
		return true
	}
	return false
}
