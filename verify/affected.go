package verify

import (
	"context"
	"errors"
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
	return AffectedReport{}, errors.New("verify: Affected not implemented")
}
