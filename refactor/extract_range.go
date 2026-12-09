package refactor

import (
	"context"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/AleksanderMako/mechanised-vibe-coding/internal/brokenpkg"
)

// stmtList is one statement list of a top level function with the nodes around it.
type stmtList struct {
	container ast.Node   // *ast.BlockStmt, *ast.CaseClause or *ast.CommClause
	stmts     []ast.Stmt // the statements of the list
	ancestors []ast.Node // enclosing nodes from the top level function down to the container's parent
}

// extractRange is a run of statements of one list, with the package variant that type checked it.
type extractRange struct {
	pkg      *packages.Package
	file     *ast.File
	filename string
	list     *stmtList
	first    int // index of the first statement in list.stmts
	last     int // index of the last statement in list.stmts
}

func (r *extractRange) stmts() []ast.Stmt { return r.list.stmts[r.first : r.last+1] }
func (r *extractRange) start() token.Pos  { return r.list.stmts[r.first].Pos() }
func (r *extractRange) end() token.Pos    { return r.list.stmts[r.last].End() }

// textEnd is where the moved text ends: after the last statement and the line comment that
// trails it on the same line, which belongs to the statement (rule 9).
func (r *extractRange) textEnd() token.Pos {
	end := r.end()
	fileSet := r.pkg.Fset
	line := fileSet.Position(end).Line
	for _, group := range r.file.Comments {
		for _, comment := range group.List {
			if comment.Pos() >= end && fileSet.Position(comment.Pos()).Line == line {
				end = comment.End()
			}
		}
	}
	return end
}

// holder is the top level function declaration holding the range.
func (r *extractRange) holder() *ast.FuncDecl {
	return r.list.ancestors[0].(*ast.FuncDecl)
}

// frame is the innermost function literal around the range, or the holder.
func (r *extractRange) frame() ast.Node {
	for index := len(r.list.ancestors) - 1; index >= 0; index-- {
		if literal, isLiteral := r.list.ancestors[index].(*ast.FuncLit); isLiteral {
			return literal
		}
	}
	return r.holder()
}

// frameSignature returns the signature of the frame, whose results a return in the range produces.
func (r *extractRange) frameSignature() *types.Signature {
	switch frame := r.frame().(type) {
	case *ast.FuncLit:
		if signature, isSignature := r.pkg.TypesInfo.TypeOf(frame).(*types.Signature); isSignature {
			return signature
		}
	case *ast.FuncDecl:
		if function, isFunc := r.pkg.TypesInfo.Defs[frame.Name].(*types.Func); isFunc {
			return function.Type().(*types.Signature)
		}
	}
	return types.NewSignatureType(nil, nil, nil, nil, nil, false)
}

// frameBody returns the body of the frame.
func (r *extractRange) frameBody() *ast.BlockStmt {
	switch frame := r.frame().(type) {
	case *ast.FuncLit:
		return frame.Body
	case *ast.FuncDecl:
		return frame.Body
	}
	return nil
}

// frameType returns the function type node of the frame, which owns the function scope.
func (r *extractRange) frameType() *ast.FuncType {
	switch frame := r.frame().(type) {
	case *ast.FuncLit:
		return frame.Type
	case *ast.FuncDecl:
		return frame.Type
	}
	return nil
}

// listScope is the scope the statements of the list declare into; the top level of a
// function body shares the function scope with the parameters and results.
func (r *extractRange) listScope() *types.Scope {
	info := r.pkg.TypesInfo
	if body := r.frameBody(); body != nil && r.list.container == ast.Node(body) {
		return info.Scopes[r.frameType()]
	}
	return info.Scopes[r.list.container]
}

// outermostLoop returns the outermost for or range statement around the range inside the holder, or nil.
func (r *extractRange) outermostLoop() (ast.Node, *ast.BlockStmt) {
	for _, node := range r.list.ancestors {
		switch loop := node.(type) {
		case *ast.ForStmt:
			return loop, loop.Body
		case *ast.RangeStmt:
			return loop, loop.Body
		}
	}
	return nil, nil
}

// listsOf returns every statement list of fn's body at any depth, function literals included,
// in source order. The block of a switch or select holds clauses, not statements, and is skipped.
func listsOf(fn *ast.FuncDecl) []*stmtList {
	if fn.Body == nil {
		return nil
	}
	clauseBlocks := map[*ast.BlockStmt]bool{}
	var lists []*stmtList
	var stack []ast.Node
	ast.Inspect(fn, func(node ast.Node) bool {
		if node == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		var statements []ast.Stmt
		isList := false
		switch typed := node.(type) {
		case *ast.SwitchStmt:
			clauseBlocks[typed.Body] = true
		case *ast.TypeSwitchStmt:
			clauseBlocks[typed.Body] = true
		case *ast.SelectStmt:
			clauseBlocks[typed.Body] = true
		case *ast.BlockStmt:
			if !clauseBlocks[typed] {
				statements, isList = typed.List, true
			}
		case *ast.CaseClause:
			statements, isList = typed.Body, true
		case *ast.CommClause:
			statements, isList = typed.Body, true
		}
		if isList {
			lists = append(lists, &stmtList{container: node, stmts: statements, ancestors: slices.Clone(stack)})
		}
		stack = append(stack, node)
		return true
	})
	return lists
}

// selectRange finds the statements of one list that the lines cover (definition of a range).
func selectRange(fileSet *token.FileSet, file *ast.File, startLine, endLine int) (*stmtList, int, int, error) {
	lineOf := func(pos token.Pos) int { return fileSet.Position(pos).Line }
	type coveredStmt struct {
		list  *stmtList
		index int
	}
	var covered []coveredStmt
	var lists []*stmtList
	for _, decl := range file.Decls {
		fn, isFunc := decl.(*ast.FuncDecl)
		if !isFunc {
			continue
		}
		for _, list := range listsOf(fn) {
			lists = append(lists, list)
			for index, statement := range list.stmts {
				if lineOf(statement.Pos()) >= startLine && lineOf(statement.End()) <= endLine {
					covered = append(covered, coveredStmt{list: list, index: index})
				}
			}
		}
	}
	// Statements nested inside a covered statement move with it and do not pick the list.
	var top []coveredStmt
	for _, candidate := range covered {
		statement := candidate.list.stmts[candidate.index]
		nested := false
		for _, other := range covered {
			outer := other.list.stmts[other.index]
			if outer != statement && outer.Pos() <= statement.Pos() && statement.End() <= outer.End() {
				nested = true
				break
			}
		}
		if !nested {
			top = append(top, candidate)
		}
	}
	if len(top) == 0 {
		return nil, 0, 0, fmt.Errorf("refactor: lines %d-%d cover no statement: %w", startLine, endLine, ErrBadRange)
	}
	// A statement that starts inside the span and ends after it is cut in two, whatever its list.
	for _, candidate := range lists {
		for _, statement := range candidate.stmts {
			from, to := lineOf(statement.Pos()), lineOf(statement.End())
			if from >= startLine && from <= endLine && to > endLine {
				return nil, 0, 0, fmt.Errorf("refactor: the statement at lines %d-%d is only partly inside lines %d-%d: %w", from, to, startLine, endLine, ErrBadRange)
			}
		}
	}
	list := top[0].list
	first, last := top[0].index, top[0].index
	for _, candidate := range top[1:] {
		if candidate.list != list {
			return nil, 0, 0, fmt.Errorf("refactor: lines %d-%d cover statements of more than one block: %w", startLine, endLine, ErrBadRange)
		}
		first, last = min(first, candidate.index), max(last, candidate.index)
	}
	for index, statement := range list.stmts {
		from, to := lineOf(statement.Pos()), lineOf(statement.End())
		inside := from >= startLine && to <= endLine
		disjoint := to < startLine || from > endLine
		if !inside && !disjoint {
			return nil, 0, 0, fmt.Errorf("refactor: the statement at lines %d-%d is only partly inside lines %d-%d: %w", from, to, startLine, endLine, ErrBadRange)
		}
		if inside && (index < first || index > last) {
			return nil, 0, 0, fmt.Errorf("refactor: lines %d-%d do not select consecutive statements: %w", startLine, endLine, ErrBadRange)
		}
	}
	return list, first, last, nil
}

// loadForFile loads the module and resolves file. A broken variant of the file's package is an error,
// since the data flow needs complete type information; other broken packages are ignored and logged.
func loadForFile(ctx context.Context, root string, opts Options, file string) (*workspace, string, error) {
	absoluteRoot, fileSet, loaded, err := loadPackages(ctx, root, opts)
	if err != nil {
		return nil, "", err
	}
	wanted := file
	if !filepath.IsAbs(wanted) {
		wanted = filepath.Join(absoluteRoot, wanted)
	}
	wanted = filepath.Clean(wanted)
	filename, packagePath := "", ""
	for _, pkg := range loaded {
		if strings.HasSuffix(pkg.ID, ".test") {
			continue
		}
		for _, candidate := range pkg.CompiledGoFiles {
			if sameFile(candidate, wanted) {
				filename, packagePath = candidate, pkg.PkgPath
				break
			}
		}
		if filename != "" {
			break
		}
	}
	if filename == "" {
		return nil, "", fmt.Errorf("refactor: %s is not in a loaded package", file)
	}
	ignored := map[*packages.Package]bool{}
	if !opts.Strict {
		var tolerated []*packages.Package
		for _, pkg := range brokenpkg.InVisitOrder(loaded) {
			if !brokenpkg.IsBroken(pkg) {
				continue
			}
			if pkg.PkgPath == packagePath {
				return nil, "", brokenPackageError(pkg)
			}
			if strings.HasSuffix(pkg.ID, ".test") || !isMatchedPackage(loaded, pkg) {
				continue
			}
			tolerated = append(tolerated, pkg)
		}
		for _, pkg := range tolerated {
			if opts.Logf != nil {
				opts.Logf("refactor: ignoring package %s: %v", pkg.ID, pkg.Errors[0])
			}
			ignored[pkg] = true
		}
	}
	work, err := newWorkspace(absoluteRoot, fileSet, loaded, ignored)
	if err != nil {
		return nil, "", err
	}
	return work, filename, nil
}

// isMatchedPackage reports whether pkg is one of the packages the patterns returned.
func isMatchedPackage(loaded []*packages.Package, pkg *packages.Package) bool {
	return slices.Contains(loaded, pkg)
}

// sameFile compares two paths, falling back to the file system for symlinked directories.
func sameFile(a, b string) bool {
	if a == b {
		return true
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// variants returns the loaded packages with importPath or its external test package,
// the plain package before its test variant so a file is analysed in the plain package when it can be.
func (w *workspace) variants(importPath string) []*packages.Package {
	base := strings.TrimSuffix(importPath, "_test")
	var result []*packages.Package
	for _, pkg := range w.packages {
		if pkg.PkgPath == base || pkg.PkgPath == base+"_test" {
			result = append(result, pkg)
		}
	}
	slices.SortStableFunc(result, func(a, b *packages.Package) int {
		return boolRank(a.ID != a.PkgPath) - boolRank(b.ID != b.PkgPath)
	})
	return result
}

func boolRank(value bool) int {
	if value {
		return 1
	}
	return 0
}

// fileIn returns the first variant holding filename and its syntax.
func fileIn(fileSet *token.FileSet, variants []*packages.Package, filename string) (*packages.Package, *ast.File) {
	for _, pkg := range variants {
		for _, file := range pkg.Syntax {
			if fileSet.Position(file.Pos()).Filename == filename {
				return pkg, file
			}
		}
	}
	return nil, nil
}
