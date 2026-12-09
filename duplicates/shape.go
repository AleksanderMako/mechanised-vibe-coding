package duplicates

import (
	"context"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"reflect"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

// shapeToken is one piece of a statement's shape: fixed text, or a local object
// that is numbered only when a whole range is compared.
type shapeToken struct {
	text  string
	local any // the local object (or a stand-in for one); nil for fixed text
}

// statementList is one scanned []ast.Stmt with what a Range needs about it.
type statementList struct {
	pkgPath  string
	file     string
	function string
	test     bool
	starts   []int // byte offset of each statement's start in file
	ends     []int // byte offset just after each statement
	lines    [][2]int
	tokens   [][]shapeToken // per statement, locals kept as object identity
	selfIDs  []int          // per statement, id of its shape with locals numbered within the statement alone
	position int            // index in the list of lists, for stable ordering
}

// collectLists walks every function of every scanned file once and returns its statement lists
// of at least minStatements statements, each statement already turned into shape tokens.
func collectLists(ctx context.Context, loaded *loadResult, minStatements int) ([]*statementList, error) {
	seenFiles := map[string]bool{}
	var lists []*statementList
	for _, pkg := range loaded.packages {
		for _, file := range pkg.Syntax {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			filename := loaded.fileSet.Position(file.Pos()).Filename
			if filename == "" || seenFiles[filename] {
				continue
			}
			seenFiles[filename] = true
			for _, decl := range file.Decls {
				fn, isFunc := decl.(*ast.FuncDecl)
				if !isFunc || fn.Body == nil {
					continue
				}
				lists = append(lists, listsOfFunction(loaded.fileSet, pkg, filename, fn, minStatements)...)
			}
		}
	}
	for index, list := range lists {
		list.position = index
	}
	return lists, nil
}

// listsOfFunction returns the statement lists of fn's body at every depth, function literals included.
func listsOfFunction(fileSet *token.FileSet, pkg *packages.Package, filename string, fn *ast.FuncDecl, minStatements int) []*statementList {
	shaper := &shaper{fileSet: fileSet, info: pkg.TypesInfo, low: fn.Pos(), high: fn.End(), standIns: map[*ast.Ident]any{}}
	name := functionName(fn)
	// The block of a switch or select holds clauses, not statements.
	clauseBlocks := map[*ast.BlockStmt]bool{}
	var lists []*statementList
	addList := func(statements []ast.Stmt) {
		if len(statements) < minStatements {
			return
		}
		list := &statementList{
			pkgPath:  pkg.PkgPath,
			file:     filename,
			function: name,
			test:     strings.HasSuffix(filename, "_test.go"),
		}
		for _, statement := range statements {
			start, end := fileSet.Position(statement.Pos()), fileSet.Position(statement.End())
			list.starts = append(list.starts, start.Offset)
			list.ends = append(list.ends, end.Offset)
			list.lines = append(list.lines, [2]int{start.Line, end.Line})
			list.tokens = append(list.tokens, shaper.statementTokens(statement))
		}
		lists = append(lists, list)
	}
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.SwitchStmt:
			clauseBlocks[typed.Body] = true
		case *ast.TypeSwitchStmt:
			clauseBlocks[typed.Body] = true
		case *ast.SelectStmt:
			clauseBlocks[typed.Body] = true
		case *ast.BlockStmt:
			if !clauseBlocks[typed] {
				addList(typed.List)
			}
		case *ast.CaseClause:
			addList(typed.Body)
		case *ast.CommClause:
			addList(typed.Body)
		}
		return true
	})
	return lists
}

// functionName returns "Name" or "Type.Method" with the receiver's base type name.
func functionName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	receiver := fn.Recv.List[0].Type
	for {
		switch typed := receiver.(type) {
		case *ast.StarExpr:
			receiver = typed.X
			continue
		case *ast.ParenExpr:
			receiver = typed.X
			continue
		case *ast.IndexExpr:
			receiver = typed.X
			continue
		case *ast.IndexListExpr:
			receiver = typed.X
			continue
		case *ast.Ident:
			return typed.Name + "." + fn.Name.Name
		}
		return fn.Name.Name
	}
}

// shaper turns statements of one top level function into shape tokens.
type shaper struct {
	fileSet  *token.FileSet
	info     *types.Info // nil when the checker produced nothing; every identifier then has no object
	low      token.Pos   // the function declaration's extent, to tell local objects
	high     token.Pos
	standIns map[*ast.Ident]any // local identity for declared identifiers that have no object
}

// statementTokens renders one statement as tokens; comments and positions never appear.
func (s *shaper) statementTokens(statement ast.Stmt) []shapeToken {
	var tokens []shapeToken
	s.emit(reflect.ValueOf(statement), &tokens)
	return tokens
}

var (
	posType          = reflect.TypeOf(token.Pos(0))
	tokenType        = reflect.TypeOf(token.Token(0))
	commentGroupType = reflect.TypeOf((*ast.CommentGroup)(nil))
	objectType       = reflect.TypeOf((*ast.Object)(nil))
	scopeType        = reflect.TypeOf((*ast.Scope)(nil))
)

// emit appends the structural rendering of value; it is equivalent to comparing printed
// source with whitespace ignored, without depending on the original layout.
func (s *shaper) emit(value reflect.Value, tokens *[]shapeToken) {
	text := func(t string) { *tokens = append(*tokens, shapeToken{text: t}) }
	switch value.Kind() {
	case reflect.Interface:
		if value.IsNil() {
			text("nil")
			return
		}
		s.emit(value.Elem(), tokens)
	case reflect.Pointer:
		if value.IsNil() {
			text("nil")
			return
		}
		switch node := value.Interface().(type) {
		case *ast.Ident:
			*tokens = append(*tokens, s.identToken(node))
			return
		case *ast.BasicLit:
			text("lit:" + node.Kind.String() + ":" + node.Value)
			return
		case *ast.BadExpr, *ast.BadStmt, *ast.BadDecl:
			// Unparsable code never matches anything, so it gets a unique token.
			text("bad@" + s.fileSet.Position(node.(ast.Node).Pos()).String())
			return
		}
		s.emit(value.Elem(), tokens)
	case reflect.Struct:
		text("{" + value.Type().Name())
		for index := 0; index < value.NumField(); index++ {
			field := value.Field(index)
			switch field.Type() {
			case posType, commentGroupType, objectType, scopeType:
				continue
			}
			s.emit(field, tokens)
		}
		text("}")
	case reflect.Slice:
		text("[")
		for index := 0; index < value.Len(); index++ {
			s.emit(value.Index(index), tokens)
		}
		text("]")
	case reflect.String:
		text(strconv.Quote(value.String()))
	case reflect.Bool:
		text(strconv.FormatBool(value.Bool()))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if value.Type() == tokenType {
			text(token.Token(value.Int()).String())
			return
		}
		text(strconv.FormatInt(value.Int(), 10))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		text(strconv.FormatUint(value.Uint(), 10))
	default:
		text(fmt.Sprintf("?%v", value.Kind()))
	}
}

// identToken applies rewrites 1 and 2 of the shape definition to one identifier.
func (s *shaper) identToken(ident *ast.Ident) shapeToken {
	if ident.Name == "_" || s.info == nil {
		return shapeToken{text: "t:" + ident.Name}
	}
	object, defined := s.info.Defs[ident]
	if object == nil {
		object = s.info.Uses[ident]
	}
	if object == nil {
		// The symbolic variable of "switch v := x.(type)" is declared but has no object;
		// it is local all the same, so its name must not matter.
		if defined && ident.Pos() >= s.low && ident.Pos() < s.high {
			standIn, known := s.standIns[ident]
			if !known {
				standIn = new(int)
				s.standIns[ident] = standIn
			}
			return shapeToken{local: standIn}
		}
		return shapeToken{text: "t:" + ident.Name}
	}
	if object.Pos().IsValid() && object.Pos() >= s.low && object.Pos() < s.high {
		if _, isPackageName := object.(*types.PkgName); !isPackageName {
			return shapeToken{local: object}
		}
	}
	return shapeToken{text: "o:" + s.objectString(object)}
}

// objectString names a non-local object so that two names are equal only for the same declaration.
func (s *shaper) objectString(object types.Object) string {
	switch typed := object.(type) {
	case *types.PkgName:
		return "import " + typed.Imported().Path()
	case *types.Func:
		object = typed.Origin()
	case *types.Var:
		object = typed.Origin()
	}
	if object.Pkg() == nil {
		return object.Name()
	}
	qualified := object.Pkg().Path() + "." + object.Name()
	switch typed := object.(type) {
	case *types.Func:
		if signature, isSignature := typed.Type().(*types.Signature); isSignature && signature.Recv() != nil {
			return object.Pkg().Path() + "." + receiverName(signature.Recv().Type()) + "." + object.Name()
		}
	case *types.Var:
		if typed.IsField() {
			// A field name alone is ambiguous between struct types; its declaration is not.
			return qualified + "@" + s.fileSet.Position(object.Pos()).String()
		}
	}
	return qualified
}

// receiverName returns the base type name of a method receiver, or "" for an unnamed type.
func receiverName(receiver types.Type) string {
	receiver = types.Unalias(receiver)
	if pointer, isPointer := receiver.(*types.Pointer); isPointer {
		receiver = types.Unalias(pointer.Elem())
	}
	if named, isNamed := receiver.(*types.Named); isNamed {
		return named.Obj().Name()
	}
	return ""
}
