package refactor

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// rangeFlow is the data flow of a range: what it needs from its function and what it hands back.
type rangeFlow struct {
	inputs   []types.Object             // locals declared before the range that it reads or writes, in order of first use
	outputs  []types.Object             // locals declared or assigned in the range and used after it
	declared int                        // outputs declared inside the range
	returns  []*ast.ReturnStmt          // returns of the frame inside the range
	results  *types.Tuple               // the frame's results
	direct   bool                       // the range ends in a return and has no outputs: return the call directly
	assigned map[types.Object]bool      // locals declared before the range that it assigns
	at       map[types.Object]token.Pos // declaration or first assignment inside the range
	// dead holds the locals declared before the range that it overwrites before reading;
	// the value is the token of the overwriting statement, DEFINE when it redeclares them itself.
	dead map[types.Object]token.Token
}

// returnedMode reports whether the call needs the returned flag (rule 7).
func (f *rangeFlow) returnedMode() bool { return len(f.returns) > 0 && !f.direct }

// isLocalValue reports whether object is a variable or constant declared inside holder.
func isLocalValue(object types.Object, holder *ast.FuncDecl) bool {
	switch typed := object.(type) {
	case *types.Var:
		if typed.IsField() {
			return false
		}
	case *types.Const:
	default:
		return false
	}
	return object.Pos().IsValid() && object.Pos() >= holder.Pos() && object.Pos() < holder.End()
}

// namedResults returns the named results of a function signature, blank ones left out.
func namedResults(signature *types.Signature) []types.Object {
	var result []types.Object
	for index := 0; index < signature.Results().Len(); index++ {
		variable := signature.Results().At(index)
		if variable.Name() != "" && variable.Name() != "_" {
			result = append(result, variable)
		}
	}
	return result
}

// signatureOf returns the signature of a function declaration or literal.
func signatureOf(info *types.Info, node ast.Node) *types.Signature {
	switch typed := node.(type) {
	case *ast.FuncLit:
		if signature, isSignature := info.TypeOf(typed).(*types.Signature); isSignature {
			return signature
		}
	case *ast.FuncDecl:
		if function, isFunc := info.Defs[typed.Name].(*types.Func); isFunc {
			return function.Type().(*types.Signature)
		}
	}
	return types.NewSignatureType(nil, nil, nil, nil, nil, false)
}

// references returns every position in holder where each local value is read or written;
// a bare return counts as a read of every named result of its function.
func references(info *types.Info, holder *ast.FuncDecl) map[types.Object][]token.Pos {
	refs := map[types.Object][]token.Pos{}
	var frames []ast.Node
	var stack []ast.Node
	ast.Inspect(holder, func(node ast.Node) bool {
		if node == nil {
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			switch top.(type) {
			case *ast.FuncDecl, *ast.FuncLit:
				frames = frames[:len(frames)-1]
			}
			return true
		}
		stack = append(stack, node)
		switch typed := node.(type) {
		case *ast.FuncDecl, *ast.FuncLit:
			frames = append(frames, node)
		case *ast.Ident:
			if object := info.Uses[typed]; object != nil && isLocalValue(object, holder) {
				refs[object] = append(refs[object], typed.Pos())
			}
		case *ast.ReturnStmt:
			if len(typed.Results) == 0 && len(frames) > 0 {
				for _, named := range namedResults(signatureOf(info, frames[len(frames)-1])) {
					refs[named] = append(refs[named], typed.Pos())
				}
			}
		}
		return true
	})
	return refs
}

// inspectOutsideLiterals walks the statements without entering function literals.
func inspectOutsideLiterals(statements []ast.Stmt, visit func(ast.Node) bool) {
	for _, statement := range statements {
		ast.Inspect(statement, func(node ast.Node) bool {
			if _, isLiteral := node.(*ast.FuncLit); isLiteral {
				return false
			}
			return visit(node)
		})
	}
}

// analyze computes the data flow of r (definitions of inputs and outputs, rules 5 to 8 and 10).
func analyze(r *extractRange) (*rangeFlow, error) {
	info := r.pkg.TypesInfo
	holder := r.holder()
	start, end := r.start(), r.end()
	refs := references(info, holder)
	flow := &rangeFlow{results: r.frameSignature().Results(), assigned: map[types.Object]bool{}, dead: map[types.Object]token.Token{}}

	firstUse := map[types.Object]token.Pos{}
	for object, positions := range refs {
		if object.Pos() >= start {
			continue
		}
		for _, pos := range positions {
			if pos >= start && pos < end {
				if known, seen := firstUse[object]; !seen || pos < known {
					firstUse[object] = pos
				}
			}
		}
	}
	for object, pos := range firstUse {
		if tok, isDead := deadOnEntry(r, object, pos); isDead {
			flow.dead[object] = tok
			continue
		}
		flow.inputs = append(flow.inputs, object)
	}
	slices.SortFunc(flow.inputs, func(a, b types.Object) int { return int(firstUse[a]) - int(firstUse[b]) })

	// Candidates for outputs: declared in the range, or declared before it and assigned in it.
	introduced := map[types.Object]token.Pos{}
	for ident, object := range info.Defs {
		if object != nil && ident.Pos() >= start && ident.Pos() < end && isLocalValue(object, holder) {
			introduced[object] = ident.Pos()
		}
	}
	declaredInside := map[types.Object]bool{}
	for object := range introduced {
		declaredInside[object] = true
	}
	note := func(expr ast.Expr) {
		if object, pos := assignedRoot(info, expr); object != nil && isLocalValue(object, holder) && object.Pos() < start {
			flow.assigned[object] = true
			if known, seen := introduced[object]; !seen || pos < known {
				introduced[object] = pos
			}
		}
	}
	for _, statement := range r.stmts() {
		ast.Inspect(statement, func(node ast.Node) bool {
			switch typed := node.(type) {
			case *ast.AssignStmt:
				for _, lhs := range typed.Lhs {
					note(lhs)
				}
			case *ast.IncDecStmt:
				note(typed.X)
			case *ast.RangeStmt:
				if typed.Tok == token.ASSIGN {
					note(typed.Key)
					note(typed.Value)
				}
			case *ast.UnaryExpr:
				if typed.Op == token.AND {
					note(typed.X)
				}
			case *ast.SelectorExpr:
				// A pointer method called on an addressable value changes that value in place.
				if selection := info.Selections[typed]; selection != nil && selection.Kind() == types.MethodVal && !selection.Indirect() {
					if signature, isSignature := selection.Obj().Type().(*types.Signature); isSignature && signature.Recv() != nil {
						if _, isPointer := types.Unalias(signature.Recv().Type()).(*types.Pointer); isPointer {
							if _, receiverIsPointer := types.Unalias(info.TypeOf(typed.X)).(*types.Pointer); !receiverIsPointer {
								note(typed.X)
							}
						}
					}
				}
			}
			return true
		})
	}
	for object := range introduced {
		if usedAfter(r, refs[object], object) {
			flow.outputs = append(flow.outputs, object)
			if declaredInside[object] {
				flow.declared++
			}
		}
	}
	slices.SortFunc(flow.outputs, func(a, b types.Object) int { return int(introduced[a]) - int(introduced[b]) })
	// A dead-on-entry variable that is neither an output nor read later in the range would be declared
	// and not used in the new function, so it stays a plain parameter.
	for object := range flow.dead {
		if !slices.Contains(flow.outputs, object) && !readInRange(r, refs[object], object) {
			delete(flow.dead, object)
			flow.inputs = append(flow.inputs, object)
		}
	}
	slices.SortFunc(flow.inputs, func(a, b types.Object) int { return int(firstUse[a]) - int(firstUse[b]) })

	inspectOutsideLiterals(r.stmts(), func(node ast.Node) bool {
		if ret, isReturn := node.(*ast.ReturnStmt); isReturn {
			flow.returns = append(flow.returns, ret)
		}
		return true
	})
	_, endsInReturn := r.list.stmts[r.last].(*ast.ReturnStmt)
	flow.direct = endsInReturn && len(flow.outputs) == 0
	flow.at = introduced
	return flow, checkFlow(r, flow)
}

// assignedRoot returns the local variable an assignment to expr changes, and the position of its identifier.
// Writes through a pointer, a slice or a map change shared memory and do not count.
func assignedRoot(info *types.Info, expr ast.Expr) (types.Object, token.Pos) {
	switch typed := expr.(type) {
	case *ast.Ident:
		if object := info.Uses[typed]; object != nil {
			return object, typed.Pos()
		}
	case *ast.ParenExpr:
		return assignedRoot(info, typed.X)
	case *ast.SelectorExpr:
		if selection := info.Selections[typed]; selection != nil && selection.Kind() == types.FieldVal && !selection.Indirect() {
			return assignedRoot(info, typed.X)
		}
	case *ast.IndexExpr:
		if _, isArray := underlyingOf(info.TypeOf(typed.X)).(*types.Array); isArray {
			return assignedRoot(info, typed.X)
		}
	}
	return nil, token.NoPos
}

func underlyingOf(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	return t.Underlying()
}

// usedAfter reports whether object is used after the range: later in the holder, or earlier in an
// enclosing loop that runs the range again, the range itself included. A plain assignment to it later in the same list, with
// no branch statement before it, ends the search there because the value of the range is dead.
func usedAfter(r *extractRange, positions []token.Pos, object types.Object) bool {
	end := r.end()
	if kill := killingStatement(r, object); kill != nil {
		for _, pos := range positions {
			if pos >= end && pos < kill.Pos() {
				return true
			}
			for _, rhs := range kill.Rhs {
				if pos >= rhs.Pos() && pos < rhs.End() {
					return true
				}
			}
		}
		return false
	}
	loop, body := r.outermostLoop()
	declaredInLoopBody := body != nil && object.Pos() >= body.Pos() && object.Pos() < body.End()
	for _, pos := range positions {
		if pos >= end {
			return true
		}
		if loop != nil && !declaredInLoopBody && pos >= loop.Pos() && pos < end {
			return true
		}
	}
	return false
}

// killingStatement returns the first statement after the range in its list that assigns object
// as a whole, when no branch statement comes before it.
func killingStatement(r *extractRange, object types.Object) *ast.AssignStmt {
	info := r.pkg.TypesInfo
	for _, statement := range r.list.stmts[r.last+1:] {
		if assign, isAssign := statement.(*ast.AssignStmt); isAssign && (assign.Tok == token.ASSIGN || assign.Tok == token.DEFINE) {
			for _, lhs := range assign.Lhs {
				if ident, isIdent := lhs.(*ast.Ident); isIdent && info.Uses[ident] == object {
					return assign
				}
			}
		}
		if hasBranch(statement) {
			return nil
		}
	}
	return nil
}

// hasBranch reports whether statement holds a break, continue, goto or fallthrough outside function literals.
func hasBranch(statement ast.Stmt) bool {
	found := false
	inspectOutsideLiterals([]ast.Stmt{statement}, func(node ast.Node) bool {
		if _, isBranch := node.(*ast.BranchStmt); isBranch {
			found = true
		}
		return !found
	})
	return found
}

// checkRange applies rule 3: it returns an error wrapping ErrCannotExtract naming the line of the first
// statement that cannot move into another function.
func checkRange(r *extractRange) error {
	info := r.pkg.TypesInfo
	holder := r.holder()
	start := r.start()
	var problem string
	var problemPos token.Pos
	report := func(pos token.Pos, text string) {
		if problem == "" {
			problem, problemPos = text, pos
		}
	}
	type frameState struct{ loops, breakables, switches int }
	var stack []ast.Node
	states := []frameState{{}}
	for _, statement := range r.stmts() {
		ast.Inspect(statement, func(node ast.Node) bool {
			if problem != "" {
				return false
			}
			if node == nil {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				state := &states[len(states)-1]
				switch top.(type) {
				case *ast.FuncLit:
					states = states[:len(states)-1]
				case *ast.ForStmt, *ast.RangeStmt:
					state.loops--
					state.breakables--
				case *ast.SwitchStmt:
					state.breakables--
					state.switches--
				case *ast.TypeSwitchStmt, *ast.SelectStmt:
					state.breakables--
				}
				return true
			}
			stack = append(stack, node)
			outside := len(states) == 1 // not inside a function literal of the range
			state := &states[len(states)-1]
			switch typed := node.(type) {
			case *ast.FuncLit:
				states = append(states, frameState{})
			case *ast.ForStmt, *ast.RangeStmt:
				state.loops++
				state.breakables++
			case *ast.SwitchStmt:
				state.breakables++
				state.switches++
			case *ast.TypeSwitchStmt, *ast.SelectStmt:
				state.breakables++
			case *ast.DeferStmt:
				if outside {
					report(typed.Pos(), "a defer would run when the new function returns")
				}
			case *ast.LabeledStmt:
				if outside {
					report(typed.Pos(), "a labeled statement")
				}
			case *ast.BranchStmt:
				if !outside {
					break
				}
				switch {
				case typed.Tok == token.GOTO:
					report(typed.Pos(), "a goto")
				case typed.Label != nil:
					report(typed.Pos(), fmt.Sprintf("a %s to a label outside the range", typed.Tok))
				case typed.Tok == token.BREAK && state.breakables == 0:
					report(typed.Pos(), "a break whose target is outside the range")
				case typed.Tok == token.CONTINUE && state.loops == 0:
					report(typed.Pos(), "a continue whose target is outside the range")
				case typed.Tok == token.FALLTHROUGH && state.switches == 0:
					report(typed.Pos(), "a fallthrough whose target is outside the range")
				}
			case *ast.DeclStmt:
				if decl, isGen := typed.Decl.(*ast.GenDecl); isGen && decl.Tok == token.TYPE {
					report(typed.Pos(), "a type declaration")
				}
			case *ast.Ident:
				object := info.Uses[typed]
				if object == nil {
					break
				}
				if typeName, isTypeName := object.(*types.TypeName); isTypeName {
					if _, isParam := typeName.Type().(*types.TypeParam); isParam {
						report(typed.Pos(), "a use of type parameter "+typeName.Name())
					} else if typeName.Pos() >= holder.Pos() && typeName.Pos() < start {
						report(typed.Pos(), "a use of type "+typeName.Name()+" declared in the function")
					}
				} else if isLocalValue(object, holder) && mentionsUnprintable(object.Type(), holder) {
					report(typed.Pos(), "a use of "+object.Name()+", whose type is a type parameter or a type declared in the function")
				}
			}
			return problem == ""
		})
		if problem != "" {
			break
		}
	}
	if problem == "" {
		return nil
	}
	position := r.pkg.Fset.Position(problemPos)
	return fmt.Errorf("refactor: %s:%d: line %d: %s: %w", position.Filename, position.Line, position.Line, problem, ErrCannotExtract)
}

// mentionsUnprintable reports whether t mentions a type parameter or a type declared inside holder,
// which the new package level function cannot name.
func mentionsUnprintable(t types.Type, holder *ast.FuncDecl) bool {
	seen := map[types.Type]bool{}
	var visit func(types.Type) bool
	visit = func(t types.Type) bool {
		if t == nil || seen[t] {
			return false
		}
		seen[t] = true
		switch typed := t.(type) {
		case *types.TypeParam:
			return true
		case *types.Alias:
			return visit(types.Unalias(typed))
		case *types.Named:
			object := typed.Obj()
			if object.Pos().IsValid() && object.Pos() >= holder.Pos() && object.Pos() < holder.End() {
				return true
			}
			for index := 0; index < typed.TypeArgs().Len(); index++ {
				if visit(typed.TypeArgs().At(index)) {
					return true
				}
			}
			return false
		case *types.Pointer:
			return visit(typed.Elem())
		case *types.Slice:
			return visit(typed.Elem())
		case *types.Array:
			return visit(typed.Elem())
		case *types.Chan:
			return visit(typed.Elem())
		case *types.Map:
			return visit(typed.Key()) || visit(typed.Elem())
		case *types.Struct:
			for index := 0; index < typed.NumFields(); index++ {
				if visit(typed.Field(index).Type()) {
					return true
				}
			}
		case *types.Tuple:
			for index := 0; index < typed.Len(); index++ {
				if visit(typed.At(index).Type()) {
					return true
				}
			}
		case *types.Signature:
			return visit(typed.Params()) || visit(typed.Results())
		case *types.Interface:
			for index := 0; index < typed.NumMethods(); index++ {
				if visit(typed.Method(index).Type()) {
					return true
				}
			}
		}
		return false
	}
	return visit(t)
}

// checkFlow applies the parts of rules 3 and 10 that need the data flow.
func checkFlow(r *extractRange, flow *rangeFlow) error {
	info := r.pkg.TypesInfo
	fail := func(pos token.Pos, text string) error {
		position := r.pkg.Fset.Position(pos)
		return fmt.Errorf("refactor: %s:%d: line %d: %s: %w", position.Filename, position.Line, position.Line, text, ErrCannotExtract)
	}
	// Rule 10: a parameter and a redeclaration of the same name cannot share the new function's scope.
	start, end := r.start(), r.end()
	var shadowPos token.Pos
	shadowName := ""
	for ident, object := range info.Defs {
		if object == nil || ident.Pos() < start || ident.Pos() >= end || ident.Name == "_" {
			continue
		}
		for _, input := range flow.inputs {
			if input.Name() == ident.Name && input != object && (shadowName == "" || ident.Pos() < shadowPos) {
				shadowPos, shadowName = ident.Pos(), ident.Name
			}
		}
	}
	if shadowName != "" {
		return fail(shadowPos, shadowName+" is read before the range redeclares it")
	}
	return nil
}

// checkGeneric rejects a generic holder: its type parameters cannot reach a package level function.
func checkGeneric(r *extractRange) error {
	holder := r.holder()
	generic := holder.Type.TypeParams != nil && len(holder.Type.TypeParams.List) > 0
	if signature := signatureOf(r.pkg.TypesInfo, holder); signature.RecvTypeParams().Len() > 0 {
		generic = true
	}
	if !generic {
		return nil
	}
	position := r.pkg.Fset.Position(holder.Pos())
	return fmt.Errorf("refactor: %s:%d: line %d: %s is generic: %w", position.Filename, position.Line, position.Line, holder.Name.Name, ErrCannotExtract)
}

// deadOnEntry reports whether the first occurrence of object in the range, at pos, is a plain
// assignment of the whole variable by a top level statement of the range that does not also read it.
// Such a value is overwritten on every path before any read, so it is not an input. Only a top level
// statement always runs, which also keeps a write inside a loop of the range from counting.
func deadOnEntry(r *extractRange, object types.Object, pos token.Pos) (token.Token, bool) {
	info := r.pkg.TypesInfo
	for _, statement := range r.stmts() {
		if pos < statement.Pos() || pos >= statement.End() {
			continue
		}
		assign, isAssign := statement.(*ast.AssignStmt)
		if !isAssign || (assign.Tok != token.ASSIGN && assign.Tok != token.DEFINE) {
			return 0, false
		}
		writes := false
		for _, lhs := range assign.Lhs {
			if ident, isIdent := lhs.(*ast.Ident); isIdent && ident.Pos() == pos && info.Uses[ident] == object {
				writes = true
			}
		}
		if !writes {
			return 0, false
		}
		read := false
		for _, rhs := range assign.Rhs {
			ast.Inspect(rhs, func(node ast.Node) bool {
				if ident, isIdent := node.(*ast.Ident); isIdent && info.Uses[ident] == object {
					read = true
				}
				return !read
			})
		}
		return assign.Tok, !read
	}
	return 0, false
}

// readInRange reports whether object is referenced in the range other than as the plain left hand
// side of an assignment.
func readInRange(r *extractRange, positions []token.Pos, object types.Object) bool {
	info := r.pkg.TypesInfo
	writes := map[token.Pos]bool{}
	for _, statement := range r.stmts() {
		ast.Inspect(statement, func(node ast.Node) bool {
			if assign, isAssign := node.(*ast.AssignStmt); isAssign && (assign.Tok == token.ASSIGN || assign.Tok == token.DEFINE) {
				for _, lhs := range assign.Lhs {
					if ident, isIdent := lhs.(*ast.Ident); isIdent && info.Uses[ident] == object {
						writes[ident.Pos()] = true
					}
				}
			}
			return true
		})
	}
	for _, pos := range positions {
		if pos >= r.start() && pos < r.end() && !writes[pos] {
			return true
		}
	}
	return false
}
