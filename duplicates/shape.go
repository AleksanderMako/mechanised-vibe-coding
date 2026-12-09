package duplicates

import (
	"context"
	"go/ast"
	"go/token"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/AleksanderMako/mechanised-vibe-coding/internal/shape"
)

// statementList is one scanned []ast.Stmt with what a Range needs about it.
type statementList struct {
	pkgPath  string
	file     string
	function string
	test     bool
	starts   []int // byte offset of each statement's start in file
	ends     []int // byte offset just after each statement
	lines    [][2]int
	tokens   [][]shape.Token // per statement, locals kept as object identity
	selfIDs  []int           // per statement, id of its shape with locals numbered within the statement alone
	position int             // index in the list of lists, for stable ordering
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
	shaper := shape.New(fileSet, pkg.TypesInfo, fn.Pos(), fn.End())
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
			list.tokens = append(list.tokens, shaper.Statement(statement))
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
