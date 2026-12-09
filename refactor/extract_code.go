package refactor

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"slices"
	"strconv"
	"strings"
)

// typeQualifier prints types in the qualification of r's file, recording an import when one is missing.
func typeQualifier(edits *editSet, r *extractRange) types.Qualifier {
	return func(pkg *types.Package) string {
		if pkg.Path() == r.pkg.PkgPath {
			return ""
		}
		return strings.TrimSuffix(qualifierFor(edits, r.pkg, r.file, pkg.Path(), pkg.Name()), ".")
	}
}

// typeText prints t for a declaration; an untyped constant gets its default type.
func typeText(t types.Type, qualifier types.Qualifier) string {
	return types.TypeString(types.Default(t), qualifier)
}

// zeroValue returns the source text of the zero value of t.
func zeroValue(t types.Type, qualifier types.Qualifier) string {
	t = types.Default(t)
	switch underlying := t.Underlying().(type) {
	case *types.Basic:
		value := "nil"
		switch {
		case underlying.Info()&types.IsBoolean != 0:
			value = "false"
		case underlying.Info()&types.IsString != 0:
			value = `""`
		case underlying.Info()&types.IsNumeric != 0:
			value = "0"
		}
		// A named type over a basic one keeps its type through a conversion.
		if _, isBasic := types.Unalias(t).(*types.Basic); !isBasic && value != "nil" {
			return typeText(t, qualifier) + "(" + value + ")"
		}
		return value
	case *types.Struct, *types.Array:
		return typeText(t, qualifier) + "{}"
	}
	return "nil"
}

// typeKey names a type independently of the package variant that checked it.
func typeKey(t types.Type) string {
	return types.TypeString(types.Default(t), func(pkg *types.Package) string { return pkg.Path() })
}

// names returns the names of objects.
func names(objects []types.Object) []string {
	result := []string{}
	for _, object := range objects {
		result = append(result, object.Name())
	}
	return result
}

// resultNames returns the names the returned form of the call site gives the frame's results:
// the frame's own names when it names them, else r0, r1, ...; a name an output already uses falls back to rN.
func resultNames(flow *rangeFlow) []string {
	taken := map[string]bool{"returned": true}
	for _, output := range flow.outputs {
		taken[output.Name()] = true
	}
	var result []string
	for index := 0; index < flow.results.Len(); index++ {
		name := flow.results.At(index).Name()
		if name == "" || name == "_" || taken[name] {
			name = "r" + strconv.Itoa(index)
		}
		taken[name] = true
		result = append(result, name)
	}
	return result
}

// checkCallSiteNames applies rule 7: the names the returned form introduces must not capture a local in scope.
func checkCallSiteNames(r *extractRange, flow *rangeFlow) error {
	if !flow.returnedMode() {
		return nil
	}
	introduced := append([]string{"returned"}, resultNames(flow)...)
	inner := r.pkg.Types.Scope().Innermost(r.start())
	if inner == nil {
		return nil
	}
	for index, name := range introduced {
		_, object := inner.LookupParent(name, r.start())
		if object == nil || !isLocalValue(object, r.holder()) {
			continue
		}
		// The frame's own named result is what the call site means to set.
		if index > 0 && object == types.Object(flow.results.At(index-1)) {
			continue
		}
		return fmt.Errorf("refactor: the call site introduces %s, which is already a local in scope at line %d: %w",
			name, r.pkg.Fset.Position(r.start()).Line, ErrConflict)
	}
	return nil
}

// checkForm applies rules 6 and 7 to the outputs; reason is empty when the call site can be written.
func checkForm(r *extractRange, flow *rangeFlow) string {
	if flow.returnedMode() {
		scope := r.listScope()
		for _, output := range flow.outputs {
			if flow.assigned[output] && output.Parent() != scope {
				return "returned form would shadow " + output.Name() + ", which is declared in an enclosing block"
			}
		}
		return ""
	}
	if flow.declared > 0 && flow.declared < len(flow.outputs) {
		return "outputs mix declared and assigned variables"
	}
	return ""
}

// extractCallSite returns the statements that replace r, indented for its position.
func extractCallSite(r *extractRange, flow *rangeFlow, callee, indent string) string {
	call := callee + "(" + strings.Join(names(flow.inputs), ", ") + ")"
	outputs := names(flow.outputs)
	switch {
	case flow.direct:
		if flow.results.Len() == 0 {
			return call + "\n" + indent + "return"
		}
		return "return " + call
	case flow.returnedMode():
		results := resultNames(flow)
		lhs := append(append(outputs, "returned"), results...)
		return strings.Join(lhs, ", ") + " := " + call + "\n" +
			indent + "if returned {\n" +
			indent + "\t" + strings.TrimSpace("return "+strings.Join(results, ", ")) + "\n" +
			indent + "}"
	case len(outputs) == 0:
		return call
	case flow.declared == len(outputs):
		return strings.Join(outputs, ", ") + " := " + call
	}
	return strings.Join(outputs, ", ") + " = " + call
}

// functionText returns the new function declaration built from the source of r.
func functionText(r *extractRange, flow *rangeFlow, name string, qualifier types.Qualifier) (string, error) {
	content, err := os.ReadFile(r.filename)
	if err != nil {
		return "", fmt.Errorf("refactor: %w", err)
	}
	fileSet := r.pkg.Fset
	startOffset, endOffset := offsetOf(fileSet, r.start()), offsetOf(fileSet, r.textEnd())
	outputs := names(flow.outputs)

	// Rule 7: every return of the frame inside the range also hands back the outputs and the flag.
	var edits []textEdit
	if flow.returnedMode() || flow.direct {
		for _, ret := range flow.returns {
			var prefix []string
			if flow.returnedMode() {
				// An output declared after this return does not exist yet; its zero value stands in (rule 7).
				for _, output := range flow.outputs {
					if (!flow.assigned[output] || flow.dead[output] != 0) && ret.Pos() < flow.at[output] {
						prefix = append(prefix, zeroValue(output.Type(), qualifier))
					} else {
						prefix = append(prefix, output.Name())
					}
				}
				prefix = append(prefix, "true")
			}
			if len(ret.Results) == 0 {
				values := append(prefix, names(namedResults(r.frameSignature()))...)
				if len(values) == 0 {
					continue
				}
				at := offsetOf(fileSet, ret.Pos()) + len("return") - startOffset
				edits = append(edits, textEdit{start: at, end: at, text: " " + strings.Join(values, ", ")})
				continue
			}
			if len(prefix) == 0 {
				continue
			}
			if len(ret.Results) == 1 && flow.results.Len() > 1 {
				return "", fmt.Errorf("refactor: %s: line %d: a return of a multi-value call cannot carry the returned flag: %w",
					r.filename, fileSet.Position(ret.Pos()).Line, ErrCannotExtract)
			}
			at := offsetOf(fileSet, ret.Results[0].Pos()) - startOffset
			edits = append(edits, textEdit{start: at, end: at, text: strings.Join(prefix, ", ") + ", "})
		}
	}
	body, err := applyEdits(r.filename, content[startOffset:endOffset], edits)
	if err != nil {
		return "", err
	}

	var params []string
	for _, input := range flow.inputs {
		params = append(params, input.Name()+" "+typeText(input.Type(), qualifier))
	}
	var resultTypes []string
	if !flow.direct {
		for _, output := range flow.outputs {
			resultTypes = append(resultTypes, typeText(output.Type(), qualifier))
		}
	}
	if flow.returnedMode() {
		resultTypes = append(resultTypes, "bool")
	}
	if flow.returnedMode() || flow.direct {
		for index := 0; index < flow.results.Len(); index++ {
			resultTypes = append(resultTypes, typeText(flow.results.At(index).Type(), qualifier))
		}
	}

	var trailing []string
	switch {
	case flow.direct:
	case flow.returnedMode():
		trailing = append(clonedStrings(outputs), "false")
		for index := 0; index < flow.results.Len(); index++ {
			trailing = append(trailing, zeroValue(flow.results.At(index).Type(), qualifier))
		}
	default:
		trailing = outputs
	}

	var builder strings.Builder
	builder.WriteString("func " + name + "(" + strings.Join(params, ", ") + ")")
	switch len(resultTypes) {
	case 0:
	case 1:
		builder.WriteString(" " + resultTypes[0])
	default:
		builder.WriteString(" (" + strings.Join(resultTypes, ", ") + ")")
	}
	builder.WriteString(" {\n\t")
	// A variable overwritten before it is read is no parameter, so a plain assignment needs it declared.
	var undeclared []types.Object
	for object, tok := range flow.dead {
		if tok == token.ASSIGN {
			undeclared = append(undeclared, object)
		}
	}
	slices.SortFunc(undeclared, func(a, b types.Object) int { return int(flow.at[a]) - int(flow.at[b]) })
	for _, object := range undeclared {
		builder.WriteString("var " + object.Name() + " " + typeText(object.Type(), qualifier) + "\n\t")
	}
	builder.Write(body)
	builder.WriteString("\n")
	if len(trailing) > 0 && !isTerminating(r.list.stmts[r.last]) {
		builder.WriteString("\treturn " + strings.Join(trailing, ", ") + "\n")
	}
	builder.WriteString("}")
	return builder.String(), nil
}

func clonedStrings(values []string) []string { return append([]string{}, values...) }

// isTerminating reports whether statement always leaves the function, so nothing may follow it.
func isTerminating(statement ast.Stmt) bool {
	switch typed := statement.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.ExprStmt:
		if call, isCall := typed.X.(*ast.CallExpr); isCall {
			if ident, isIdent := call.Fun.(*ast.Ident); isIdent && ident.Name == "panic" {
				return true
			}
		}
	case *ast.BlockStmt:
		return len(typed.List) > 0 && isTerminating(typed.List[len(typed.List)-1])
	case *ast.IfStmt:
		return typed.Else != nil && isTerminating(typed.Body) && isTerminating(typed.Else)
	}
	return false
}

// indentOf returns the whitespace that starts the line holding pos.
func indentOf(content []byte, offset int) string {
	lineStart := offset
	for lineStart > 0 && content[lineStart-1] != '\n' {
		lineStart--
	}
	end := lineStart
	for end < offset && (content[end] == ' ' || content[end] == '\t') {
		end++
	}
	return string(content[lineStart:end])
}
