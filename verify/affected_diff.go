package verify

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// declVersion is the printed text of one declaration key on one side of the diff.
type declVersion struct {
	texts []string // one entry per declaration with this key, in file order (init and _ repeat)
	file  string   // repository path of the first file holding it
}

// packageSide holds every declaration of the changed files of one package on one side.
type packageSide map[string]*declVersion

// changedPackageKey groups changed files that share a namespace: their directory, and whether
// they belong to the external test package of that directory.
type changedPackageKey struct {
	dir      string // repository path of the directory
	external bool   // the files declare package p_test
}

// gitSession runs git for one Affected call from the top of the work tree.
type gitSession struct {
	topLevel string // resolved top directory of the work tree
	base     string // resolved commit hash of the base
}

// resolveBase turns the revision into a commit hash, failing with an error naming it.
func resolveBase(ctx context.Context, topLevel, revision string) (string, error) {
	result, err := runCommand(ctx, topLevel, "git", "rev-parse", "--verify", "--quiet", revision+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("verify: git rev-parse %s: %w", revision, err)
	}
	if result.exitCode != 0 {
		return "", fmt.Errorf("verify: cannot resolve base revision %q", revision)
	}
	return strings.TrimSpace(result.output), nil
}

// changedFiles lists the repository paths that differ between the base and the working tree:
// committed since the base, staged, unstaged and untracked.
func (g gitSession) changedFiles(ctx context.Context) ([]string, error) {
	diff, err := runCommand(ctx, g.topLevel, "git", "diff", "--name-only", "-z", "--no-renames", g.base, "--")
	if err != nil {
		return nil, fmt.Errorf("verify: git diff: %w", err)
	}
	if diff.exitCode != 0 {
		return nil, fmt.Errorf("verify: git diff failed: %s", strings.TrimSpace(diff.output))
	}
	status, err := runCommand(ctx, g.topLevel, "git", "status", "--porcelain", "-z", "--untracked-files=all")
	if err != nil {
		return nil, fmt.Errorf("verify: git status: %w", err)
	}
	if status.exitCode != 0 {
		return nil, fmt.Errorf("verify: git status failed: %s", strings.TrimSpace(status.output))
	}
	paths := statusPaths(status.output)
	for _, path := range strings.Split(diff.output, "\x00") {
		paths = append(paths, path)
	}
	return sortedUnique(paths), nil
}

// baseFile returns the content of path at the base, or false when the base has no such file.
func (g gitSession) baseFile(ctx context.Context, path string) ([]byte, bool, error) {
	exists, err := runCommand(ctx, g.topLevel, "git", "cat-file", "-e", g.base+":"+path)
	if err != nil {
		return nil, false, fmt.Errorf("verify: git cat-file %s: %w", path, err)
	}
	if exists.exitCode != 0 {
		return nil, false, nil
	}
	// Read stdout alone so a git warning on stderr cannot end up in the parsed source.
	content, err := gitOutput(ctx, g.topLevel, "show", g.base+":"+path)
	if err != nil {
		return nil, false, fmt.Errorf("verify: git show %s:%s: %w", g.base, path, err)
	}
	return content, true, nil
}

// countsAsSource reports whether a repository path is a .go file under root outside testdata and vendor.
func countsAsSource(root, topLevel, repoPath string) bool {
	if !strings.HasSuffix(repoPath, ".go") {
		return false
	}
	relative, ok := relativeTo(root, filepath.Join(topLevel, filepath.FromSlash(repoPath)))
	if !ok {
		return false
	}
	for _, element := range strings.Split(filepath.ToSlash(relative), "/") {
		if element == "testdata" || element == "vendor" {
			return false
		}
	}
	return true
}

// relativeTo returns path relative to root, or false when it lies outside root.
func relativeTo(root, path string) (string, bool) {
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", false
	}
	return relative, true
}

// changedDecl is one changed declaration before its import path is known.
type changedDecl struct {
	pkg     changedPackageKey
	name    string
	file    string // repository path
	deleted bool
}

// findChangedDecls parses both sides of every changed file and compares their declarations by key.
func (g gitSession) findChangedDecls(ctx context.Context, root string, paths []string) ([]changedDecl, error) {
	baseSides := map[changedPackageKey]packageSide{}
	treeSides := map[changedPackageKey]packageSide{}
	var order []changedPackageKey
	remember := func(key changedPackageKey) {
		if baseSides[key] == nil && treeSides[key] == nil {
			order = append(order, key)
		}
		if baseSides[key] == nil {
			baseSides[key] = packageSide{}
		}
		if treeSides[key] == nil {
			treeSides[key] = packageSide{}
		}
	}
	for _, path := range paths {
		if !countsAsSource(root, g.topLevel, path) {
			continue
		}
		baseContent, atBase, err := g.baseFile(ctx, path)
		if err != nil {
			return nil, err
		}
		treeContent, err := os.ReadFile(filepath.Join(g.topLevel, filepath.FromSlash(path)))
		inTree := err == nil
		if err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("verify: read %s: %w", path, err)
		}
		if atBase {
			if err := addDecls(baseSides, remember, path, baseContent, "base "+path); err != nil {
				return nil, err
			}
		}
		if inTree {
			if err := addDecls(treeSides, remember, path, treeContent, path); err != nil {
				return nil, err
			}
		}
	}
	var changed []changedDecl
	for _, key := range order {
		base, tree := baseSides[key], treeSides[key]
		for name, now := range tree {
			before, existed := base[name]
			if !existed || strings.Join(before.texts, "\n") != strings.Join(now.texts, "\n") {
				changed = append(changed, changedDecl{pkg: key, name: name, file: now.file})
			}
		}
		for name, before := range base {
			if _, exists := tree[name]; !exists {
				changed = append(changed, changedDecl{pkg: key, name: name, file: before.file, deleted: true})
			}
		}
	}
	return changed, nil
}

// addDecls parses one file and records the printed text of each of its top level declarations.
func addDecls(sides map[changedPackageKey]packageSide, remember func(changedPackageKey), path string, content []byte, label string) error {
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, path, content, parser.ParseComments)
	if err != nil {
		return fmt.Errorf("verify: parse %s: %w", label, err)
	}
	key := changedPackageKey{
		dir:      filepath.ToSlash(filepath.Dir(filepath.FromSlash(path))),
		external: strings.HasSuffix(path, "_test.go") && strings.HasSuffix(file.Name.Name, "_test"),
	}
	remember(key)
	side := sides[key]
	for _, decl := range file.Decls {
		for _, named := range declTexts(fileSet, file, decl) {
			version := side[named.name]
			if version == nil {
				version = &declVersion{file: path}
				side[named.name] = version
			}
			version.texts = append(version.texts, named.text)
		}
	}
	return nil
}

// namedText is the printed form of one declaration under its key.
type namedText struct {
	name string
	text string
}

// declTexts prints each declaration that decl introduces, without its doc comment.
func declTexts(fileSet *token.FileSet, file *ast.File, decl ast.Decl) []namedText {
	switch decl := decl.(type) {
	case *ast.FuncDecl:
		decl.Doc = nil
		return []namedText{{name: funcDeclKey(decl), text: printDecl(fileSet, file, decl)}}
	case *ast.GenDecl:
		var texts []namedText
		for _, spec := range decl.Specs {
			switch spec := spec.(type) {
			case *ast.ValueSpec:
				spec.Doc, spec.Comment = nil, nil
				// The keyword decides between var and const, so it is part of the text.
				text := decl.Tok.String() + " " + printDecl(fileSet, file, spec)
				for _, name := range spec.Names {
					texts = append(texts, namedText{name: name.Name, text: text})
				}
			case *ast.TypeSpec:
				spec.Doc, spec.Comment = nil, nil
				texts = append(texts, namedText{name: spec.Name.Name, text: printDecl(fileSet, file, spec)})
			}
		}
		return texts
	}
	return nil
}

// printDecl prints node with go/printer, keeping only the comments inside it.
func printDecl(fileSet *token.FileSet, file *ast.File, node ast.Node) string {
	var inside []*ast.CommentGroup
	for _, group := range file.Comments {
		if group.Pos() >= node.Pos() && group.End() <= node.End() {
			inside = append(inside, group)
		}
	}
	var buffer bytes.Buffer
	config := printer.Config{Mode: printer.UseSpaces | printer.TabIndent, Tabwidth: 8}
	if err := config.Fprint(&buffer, fileSet, &printer.CommentedNode{Node: node, Comments: inside}); err != nil {
		// Printing a freshly parsed node does not fail; fall back to the position range just in case.
		return fmt.Sprintf("unprintable %d-%d", node.Pos(), node.End())
	}
	return buffer.String()
}

// funcDeclKey names a function "Name" and a method "Type.Method".
func funcDeclKey(decl *ast.FuncDecl) string {
	if decl.Recv == nil || len(decl.Recv.List) == 0 {
		return decl.Name.Name
	}
	return receiverBaseName(decl.Recv.List[0].Type) + "." + decl.Name.Name
}

// receiverBaseName strips pointers, parentheses and type parameters from a receiver type.
func receiverBaseName(expr ast.Expr) string {
	for {
		switch typed := expr.(type) {
		case *ast.StarExpr:
			expr = typed.X
		case *ast.ParenExpr:
			expr = typed.X
		case *ast.IndexExpr:
			expr = typed.X
		case *ast.IndexListExpr:
			expr = typed.X
		case *ast.Ident:
			return typed.Name
		default:
			return ""
		}
	}
}

// modulePaths finds the import path of a directory from the nearest go.mod at or above it within root.
type modulePaths struct {
	root  string
	cache map[string]string // directory to its module root and module path, joined by a newline
}

// importPath returns the import path of the package in dir, an absolute directory under root.
func (m *modulePaths) importPath(dir string) string {
	for current := dir; ; current = filepath.Dir(current) {
		if modulePath := m.moduleOf(current); modulePath != "" {
			relative, _ := filepath.Rel(current, dir)
			if relative == "." {
				return modulePath
			}
			return modulePath + "/" + filepath.ToSlash(relative)
		}
		if current == m.root || filepath.Dir(current) == current {
			relative, _ := filepath.Rel(m.root, dir)
			return filepath.ToSlash(relative)
		}
	}
}

// moduleOf returns the module path declared by dir/go.mod, or empty when there is none.
func (m *modulePaths) moduleOf(dir string) string {
	if cached, known := m.cache[dir]; known {
		return cached
	}
	modulePath := ""
	if content, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
		scanner := bufio.NewScanner(bytes.NewReader(content))
		for scanner.Scan() {
			fields := strings.Fields(scanner.Text())
			if len(fields) >= 2 && fields[0] == "module" {
				modulePath = strings.Trim(fields[1], `"`)
				break
			}
		}
	}
	m.cache[dir] = modulePath
	return modulePath
}

// sortChanged orders changed declarations by package, then name.
func sortChanged(changed []Changed) {
	sort.Slice(changed, func(i, j int) bool {
		if changed[i].Package != changed[j].Package {
			return changed[i].Package < changed[j].Package
		}
		if changed[i].Name != changed[j].Name {
			return changed[i].Name < changed[j].Name
		}
		return !changed[i].Deleted && changed[j].Deleted
	})
}
