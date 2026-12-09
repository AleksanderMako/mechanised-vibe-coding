// Package shape renders statements as tokens in which local identifiers keep only
// their identity and every other identifier is replaced by what it resolves to,
// so two statement runs compare equal when they differ only in local names.
// It is the shape rule of stage 11, shared by duplicates and refactor.
package shape

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"reflect"
	"strconv"
)

// Token is one piece of a statement's shape: fixed text, or a local object
// that is numbered only when a whole range is compared.
type Token struct {
	Text  string
	Local any // the local object (or a stand-in for one); nil for fixed text
}

// Shaper turns statements of one top level function into tokens.
type Shaper struct {
	fileSet  *token.FileSet
	info     *types.Info // nil when the checker produced nothing; every identifier then has no object
	low      token.Pos   // the function declaration's extent, to tell local objects
	high     token.Pos
	standIns map[*ast.Ident]any // local identity for declared identifiers that have no object
}

// New returns a Shaper for the top level function spanning [low, high).
func New(fileSet *token.FileSet, info *types.Info, low, high token.Pos) *Shaper {
	return &Shaper{fileSet: fileSet, info: info, low: low, high: high, standIns: map[*ast.Ident]any{}}
}

// Statement renders one statement as tokens; comments and positions never appear.
func (s *Shaper) Statement(statement ast.Stmt) []Token {
	var tokens []Token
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
func (s *Shaper) emit(value reflect.Value, tokens *[]Token) {
	text := func(t string) { *tokens = append(*tokens, Token{Text: t}) }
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
func (s *Shaper) identToken(ident *ast.Ident) Token {
	if ident.Name == "_" || s.info == nil {
		return Token{Text: "t:" + ident.Name}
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
			return Token{Local: standIn}
		}
		return Token{Text: "t:" + ident.Name}
	}
	if object.Pos().IsValid() && object.Pos() >= s.low && object.Pos() < s.high {
		if _, isPackageName := object.(*types.PkgName); !isPackageName {
			return Token{Local: object}
		}
	}
	return Token{Text: "o:" + s.objectString(object)}
}

// objectString names a non-local object so that two names are equal only for the same declaration.
func (s *Shaper) objectString(object types.Object) string {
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
