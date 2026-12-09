package verify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// AffectedOptions controls Affected.
type AffectedOptions struct {
	Root     string   // module root, required
	Base     string   // git revision; empty means HEAD
	Patterns []string // packages to load for reachability, relative to Root; empty means ./...
	Race     bool     // pass -race when running
	Run      bool     // run the affected tests after computing them
}

// Changed is one changed declaration.
type Changed struct {
	Package string // import path
	Name    string // "Name" or "Type.Method"
	File    string // absolute path, the working tree file, or the base file's path for a deletion
	Deleted bool
}

// AffectedTest is one test that reaches a changed declaration.
type AffectedTest struct {
	Package string   // the package pattern to pass to go test, "./dir" relative to Root
	Name    string   // TestXxx
	File    string   // absolute path
	Reaches []string // the changed declarations it reaches, as "import/path.Name", sorted
}

// AffectedReport is what Affected found and, with Run, what go test said.
type AffectedReport struct {
	Changed []Changed      // sorted by Package, Name
	Tests   []AffectedTest // sorted by Package, Name
	Ran     bool           // Run was set and there was at least one test
	OK      bool           // every run passed; true when nothing ran
	Output  string         // go test output, verbatim, when a run failed; empty otherwise
}

// Affected lists the changed declarations and the tests that reach them,
// and runs those tests when opts.Run.
func Affected(ctx context.Context, opts AffectedOptions) (AffectedReport, error) {
	if opts.Root == "" {
		return AffectedReport{}, fmt.Errorf("verify: root is empty")
	}
	// Paths are reported under Root as given, while comparisons use the symlink free form git prints.
	givenRoot, err := filepath.Abs(opts.Root)
	if err != nil {
		return AffectedReport{}, fmt.Errorf("verify: root %s: %w", opts.Root, err)
	}
	if info, err := os.Stat(filepath.Join(givenRoot, "go.mod")); err != nil || info.IsDir() {
		return AffectedReport{}, fmt.Errorf("verify: %s does not contain go.mod", opts.Root)
	}
	root, err := realPath(givenRoot)
	if err != nil {
		return AffectedReport{}, fmt.Errorf("verify: root %s: %w", opts.Root, err)
	}
	topLevel, err := gitTopLevel(ctx, root)
	if err != nil {
		return AffectedReport{}, err
	}
	revision := opts.Base
	if revision == "" {
		revision = "HEAD"
	}
	base, err := resolveBase(ctx, topLevel, revision)
	if err != nil {
		return AffectedReport{}, err
	}
	session := gitSession{topLevel: topLevel, base: base}
	paths, err := session.changedFiles(ctx)
	if err != nil {
		return AffectedReport{}, err
	}
	decls, err := session.findChangedDecls(ctx, root, paths)
	if err != nil {
		return AffectedReport{}, err
	}
	graph, err := loadGraph(ctx, root, opts.Patterns)
	if err != nil {
		return AffectedReport{}, err
	}

	report := AffectedReport{Changed: []Changed{}, Tests: []AffectedTest{}, OK: true}
	modules := &modulePaths{root: root, cache: map[string]string{}}
	for _, decl := range decls {
		report.Changed = append(report.Changed, Changed{
			Package: changedImportPath(decl, topLevel, graph, modules),
			Name:    decl.name,
			File:    displayPath(givenRoot, root, filepath.Join(topLevel, filepath.FromSlash(decl.file))),
			Deleted: decl.deleted,
		})
	}
	sortChanged(report.Changed)
	report.Tests = affectedTests(graph, report.Changed, givenRoot, root)

	if opts.Run && len(report.Tests) > 0 {
		report.Ran = true
		ok, output, err := runAffected(ctx, root, report.Tests, opts.Race)
		if err != nil {
			return report, err
		}
		report.OK = ok
		report.Output = output
	}
	return report, nil
}

// changedImportPath prefers the import path of the loaded package compiling the file,
// and otherwise derives it from the nearest go.mod.
func changedImportPath(decl changedDecl, topLevel string, graph *referenceGraph, modules *modulePaths) string {
	file := filepath.Join(topLevel, filepath.FromSlash(decl.file))
	if importPath, known := graph.fileToPkg[file]; known {
		return importPath
	}
	importPath := modules.importPath(filepath.Dir(file))
	if decl.pkg.external {
		importPath += "_test"
	}
	return importPath
}

// displayPath rewrites a resolved path under resolvedRoot to lie under the root the caller gave.
func displayPath(givenRoot, resolvedRoot, path string) string {
	relative, ok := relativeTo(resolvedRoot, path)
	if !ok {
		return path
	}
	return filepath.Join(givenRoot, relative)
}

// affectedTests finds, for every test function, the changed declarations it reaches.
func affectedTests(graph *referenceGraph, changed []Changed, givenRoot, root string) []AffectedTest {
	reverse := graph.reverseEdges()
	reachesByTest := map[string][]string{}
	for _, decl := range changed {
		// A deleted declaration no longer exists, so nothing reaches it.
		if decl.Deleted {
			continue
		}
		target := decl.Package + "." + decl.Name
		for node := range graph.reachersOf(target, reverse) {
			reachesByTest[node] = append(reachesByTest[node], target)
		}
	}
	tests := []AffectedTest{}
	for _, test := range graph.tests {
		reaches := reachesByTest[test.node]
		if len(reaches) == 0 {
			continue
		}
		tests = append(tests, AffectedTest{
			Package: packagePatternOf(root, filepath.Dir(test.file)),
			Name:    test.name,
			File:    displayPath(givenRoot, root, test.file),
			Reaches: sortedUnique(reaches),
		})
	}
	sort.Slice(tests, func(i, j int) bool {
		if tests[i].Package != tests[j].Package {
			return tests[i].Package < tests[j].Package
		}
		if tests[i].Name != tests[j].Name {
			return tests[i].Name < tests[j].Name
		}
		return tests[i].File < tests[j].File
	})
	return tests
}

// runAffected runs the tests with one go test per package pattern, in order, and
// returns whether all passed and the concatenated output of the failed runs.
func runAffected(ctx context.Context, root string, tests []AffectedTest, race bool) (bool, string, error) {
	ok := true
	var failed strings.Builder
	for start := 0; start < len(tests); {
		end := start
		var names []string
		for end < len(tests) && tests[end].Package == tests[start].Package {
			names = append(names, tests[end].Name)
			end++
		}
		args := []string{"test", "-count=1"}
		if race {
			args = append(args, "-race")
		}
		args = append(args, "-run", "^("+strings.Join(sortedUnique(names), "|")+")$", tests[start].Package)
		result, err := runCommand(ctx, root, "go", args...)
		if err != nil {
			return false, failed.String(), fmt.Errorf("verify: go test %s: %w", tests[start].Package, err)
		}
		if result.exitCode != 0 {
			ok = false
			failed.WriteString(result.output)
		}
		start = end
	}
	return ok, failed.String(), nil
}

// gitOutput runs git in dir and returns its standard output alone; a non-zero exit is an error with stderr.
func gitOutput(ctx context.Context, dir string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = dir
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}
