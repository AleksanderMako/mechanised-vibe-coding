package duplicates

import (
	"context"
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/AleksanderMako/mechanised-vibe-coding/internal/brokenpkg"
)

// loadMode asks for syntax and full type information of the matched packages only;
// dependencies come from export data, which is enough to resolve their objects.
const loadMode = packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports |
	packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedModule

// loadResult holds the packages one Find call scans.
type loadResult struct {
	fileSet  *token.FileSet
	packages []*packages.Package // matched packages and test variants to scan, sound ones and non-test variants first
	logLines []string            // one line per tolerated broken package, in packages.Visit order
}

// load type checks the packages matched by opts under root; with opts.Strict it fails on any package error.
func load(ctx context.Context, root string, opts Options) (*loadResult, error) {
	absoluteRoot, err := checkRoot(root)
	if err != nil {
		return nil, err
	}
	patterns := opts.Patterns
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	fileSet := token.NewFileSet()
	config := &packages.Config{
		Context: ctx,
		Mode:    loadMode,
		Dir:     absoluteRoot,
		Tests:   !opts.ExcludeTests,
		Fset:    fileSet,
	}
	loaded, err := packages.Load(config, patterns...)
	if err != nil {
		return nil, fmt.Errorf("duplicates: load packages: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if opts.Strict {
		// Report the first broken package so no partial answer is ever returned.
		for _, pkg := range loaded {
			if brokenpkg.IsBroken(pkg) {
				return nil, fmt.Errorf("duplicates: package %s: %v", pkg.ID, pkg.Errors[0])
			}
		}
	}
	result := &loadResult{fileSet: fileSet}
	isMatched := map[*packages.Package]bool{}
	for _, pkg := range loaded {
		// The generated test main lives in the build cache and only calls the test functions.
		if strings.HasSuffix(pkg.ID, ".test") {
			continue
		}
		isMatched[pkg] = true
		result.packages = append(result.packages, pkg)
	}
	for _, pkg := range brokenpkg.InVisitOrder(loaded) {
		if isMatched[pkg] && brokenpkg.IsBroken(pkg) {
			result.logLines = append(result.logLines,
				fmt.Sprintf("duplicates: package %s has errors, results there are best effort: %v", pkg.ID, pkg.Errors[0]))
		}
	}
	// A file shared by a package and its test variant is scanned once (rule 9);
	// prefer the variant with sound type information, then the plain package.
	sort.SliceStable(result.packages, func(i, j int) bool {
		a, b := result.packages[i], result.packages[j]
		if brokenpkg.IsBroken(a) != brokenpkg.IsBroken(b) {
			return !brokenpkg.IsBroken(a)
		}
		if (a.ID == a.PkgPath) != (b.ID == b.PkgPath) {
			return a.ID == a.PkgPath
		}
		return a.ID < b.ID
	})
	return result, nil
}

// emitLogLines hands each line to logf, which may be nil for silence.
func emitLogLines(lines []string, logf func(format string, args ...any)) {
	if logf == nil {
		return
	}
	for _, line := range lines {
		logf("%s", line)
	}
}

// checkRoot returns root as an absolute path after making sure it holds a go.mod.
func checkRoot(root string) (string, error) {
	if root == "" {
		return "", fmt.Errorf("duplicates: root is empty")
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("duplicates: resolve root: %w", err)
	}
	info, err := os.Stat(filepath.Join(absoluteRoot, "go.mod"))
	if err != nil || info.IsDir() {
		return "", fmt.Errorf("duplicates: %s does not contain go.mod", root)
	}
	return absoluteRoot, nil
}
