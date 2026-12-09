package verify

import (
	"context"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/packages"

	"github.com/AleksanderMako/mechanised-vibe-coding/internal/brokenpkg"
)

// affectedLoadMode asks for syntax and full type information of the matched packages;
// dependencies come from export data, which is enough to resolve the objects they declare.
const affectedLoadMode = packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports |
	packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedModule

// testFunc is one TestXxx function found in the loaded packages.
type testFunc struct {
	node string // "import/path.TestXxx"
	name string
	file string // resolved absolute path
}

// referenceGraph maps each top level declaration, as "import/path.Name", to the ones it references.
type referenceGraph struct {
	edges     map[string]map[string]bool
	tests     []testFunc
	fileToPkg map[string]string // resolved file path to the import path of the package compiling it
}

// loadGraph type checks the packages matching patterns and builds the reference graph and test list.
func loadGraph(ctx context.Context, root string, patterns []string) (*referenceGraph, error) {
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	config := &packages.Config{
		Context: ctx,
		Mode:    affectedLoadMode,
		Dir:     root,
		Tests:   true,
		Fset:    token.NewFileSet(),
	}
	loaded, err := packages.Load(config, patterns...)
	if err != nil {
		return nil, fmt.Errorf("verify: load packages: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// A wrong answer is worse than none, so any broken package stops the analysis.
	for _, pkg := range loaded {
		if brokenpkg.IsBroken(pkg) {
			return nil, fmt.Errorf("verify: package %s: %v", pkg.ID, pkg.Errors[0])
		}
	}
	graph := &referenceGraph{edges: map[string]map[string]bool{}, fileToPkg: map[string]string{}}
	seenTests := map[string]bool{}
	resolved := map[string]string{}
	for _, pkg := range loaded {
		// The generated test main only calls the test functions.
		if strings.HasSuffix(pkg.ID, ".test") {
			continue
		}
		if pkg.Types == nil || pkg.TypesInfo == nil {
			return nil, fmt.Errorf("verify: package %s has no type information", pkg.ID)
		}
		for index, file := range pkg.Syntax {
			fileName := config.Fset.Position(file.Package).Filename
			if index < len(pkg.CompiledGoFiles) && fileName == "" {
				fileName = pkg.CompiledGoFiles[index]
			}
			fileName = resolveCached(fileName, resolved)
			graph.fileToPkg[fileName] = pkg.PkgPath
			graph.addFile(pkg, file)
			if strings.HasSuffix(fileName, "_test.go") {
				for _, test := range testFuncs(pkg, file) {
					test.file = fileName
					if !seenTests[test.node] {
						seenTests[test.node] = true
						graph.tests = append(graph.tests, test)
					}
				}
			}
		}
	}
	return graph, nil
}

// resolveCached resolves symlinks in path, remembering each answer.
func resolveCached(path string, cache map[string]string) string {
	if resolved, known := cache[path]; known {
		return resolved
	}
	resolved, err := realPath(path)
	if err != nil {
		resolved = path
	}
	cache[path] = resolved
	return resolved
}

// addFile records the references of every top level declaration of file.
func (g *referenceGraph) addFile(pkg *packages.Package, file *ast.File) {
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			g.addReferences(pkg, pkg.PkgPath+"."+funcDeclKey(decl), decl)
		case *ast.GenDecl:
			// Types are not followed further: only functions, methods, variables and constants pass reachability on.
			if decl.Tok != token.VAR && decl.Tok != token.CONST {
				continue
			}
			for _, spec := range decl.Specs {
				valueSpec, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for _, name := range valueSpec.Names {
					g.addReferences(pkg, pkg.PkgPath+"."+name.Name, valueSpec)
				}
			}
		}
	}
}

// addReferences adds an edge from node to the top level declaration of every identifier used inside syntax.
func (g *referenceGraph) addReferences(pkg *packages.Package, node string, syntax ast.Node) {
	targets := g.edges[node]
	if targets == nil {
		targets = map[string]bool{}
		g.edges[node] = targets
	}
	ast.Inspect(syntax, func(current ast.Node) bool {
		ident, ok := current.(*ast.Ident)
		if !ok {
			return true
		}
		if object := pkg.TypesInfo.Uses[ident]; object != nil {
			if target := topLevelKey(object); target != "" {
				targets[target] = true
			}
		}
		return true
	})
}

// topLevelKey names the package level declaration of object as "import/path.Name" or
// "import/path.Type.Method", or returns empty for locals, fields and interface methods.
func topLevelKey(object types.Object) string {
	if object.Pkg() == nil {
		return ""
	}
	path := object.Pkg().Path()
	switch typed := object.(type) {
	case *types.Func:
		typed = typed.Origin()
		signature, ok := typed.Type().(*types.Signature)
		if !ok {
			return ""
		}
		receiver := signature.Recv()
		if receiver == nil {
			return path + "." + typed.Name()
		}
		receiverType := receiver.Type()
		if pointer, isPointer := receiverType.(*types.Pointer); isPointer {
			receiverType = pointer.Elem()
		}
		// An interface method has an interface receiver; calls through it are dynamic and not followed.
		named, isNamed := types.Unalias(receiverType).(*types.Named)
		if !isNamed {
			return ""
		}
		if _, isInterface := named.Underlying().(*types.Interface); isInterface {
			return ""
		}
		return path + "." + named.Origin().Obj().Name() + "." + typed.Name()
	case *types.Var, *types.Const, *types.TypeName:
		if object.Parent() != object.Pkg().Scope() {
			return ""
		}
		return path + "." + object.Name()
	}
	return ""
}

// testFuncs returns the func TestXxx(*testing.T) declarations of file.
func testFuncs(pkg *packages.Package, file *ast.File) []testFunc {
	var tests []testFunc
	for _, decl := range file.Decls {
		funcDecl, ok := decl.(*ast.FuncDecl)
		if !ok || funcDecl.Recv != nil || !isTestName(funcDecl.Name.Name) {
			continue
		}
		object, ok := pkg.TypesInfo.Defs[funcDecl.Name].(*types.Func)
		if !ok || !takesTestingT(object.Type().(*types.Signature)) {
			continue
		}
		tests = append(tests, testFunc{node: pkg.PkgPath + "." + funcDecl.Name.Name, name: funcDecl.Name.Name})
	}
	return tests
}

// isTestName applies the go test rule: "Test" followed by nothing or by a non lower case letter.
func isTestName(name string) bool {
	if !strings.HasPrefix(name, "Test") {
		return false
	}
	if len(name) == len("Test") {
		return true
	}
	next, _ := utf8.DecodeRuneInString(name[len("Test"):])
	return !unicode.IsLower(next)
}

// takesTestingT reports whether signature is func(*testing.T) without results or type parameters.
func takesTestingT(signature *types.Signature) bool {
	if signature.Params().Len() != 1 || signature.Results().Len() != 0 || signature.TypeParams().Len() != 0 {
		return false
	}
	pointer, ok := signature.Params().At(0).Type().(*types.Pointer)
	if !ok {
		return false
	}
	named, ok := types.Unalias(pointer.Elem()).(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "testing" && named.Obj().Name() == "T"
}

// reachersOf returns every node that reaches target through the graph, target included.
func (g *referenceGraph) reachersOf(target string, reverse map[string][]string) map[string]bool {
	reached := map[string]bool{target: true}
	queue := []string{target}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, predecessor := range reverse[current] {
			if !reached[predecessor] {
				reached[predecessor] = true
				queue = append(queue, predecessor)
			}
		}
	}
	return reached
}

// reverseEdges maps each node to the nodes that reference it.
func (g *referenceGraph) reverseEdges() map[string][]string {
	reverse := map[string][]string{}
	for from, targets := range g.edges {
		for to := range targets {
			reverse[to] = append(reverse[to], from)
		}
	}
	return reverse
}

// packagePatternOf returns "./dir" for a directory under root, or "." for root itself.
func packagePatternOf(root, dir string) string {
	relative, err := filepath.Rel(root, dir)
	if err != nil || relative == "." {
		return "."
	}
	return "./" + filepath.ToSlash(relative)
}
