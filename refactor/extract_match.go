package refactor

import (
	"context"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"slices"
	"strings"

	"github.com/AleksanderMako/mechanised-vibe-coding/internal/shape"
)

// candidate is a range elsewhere in the package with the shape of the extracted one.
type candidate struct {
	match   *extractRange
	mapping map[any]any // local of the extracted range -> local of the match
	start   int         // byte offsets in match.filename
	end     int
}

// replaceMatches applies rule 11: every match of target in its package, test files and external
// test package included, is replaced by a call to name. It returns the number of matches replaced.
func replaceMatches(ctx context.Context, work *workspace, target *extractRange, flow *rangeFlow, name string, edits *editSet) (int, error) {
	fileSet := work.fileSet
	holder := target.holder()
	original := shape.New(fileSet, target.pkg.TypesInfo, holder.Pos(), holder.End())
	var want [][]shape.Token
	for _, statement := range target.stmts() {
		want = append(want, original.Statement(statement))
	}
	length := len(want)

	var candidates []candidate
	seenFiles := map[string]bool{}
	for _, pkg := range work.variants(target.pkg.PkgPath) {
		for _, file := range pkg.Syntax {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			filename := fileSet.Position(file.Pos()).Filename
			if seenFiles[filename] {
				continue
			}
			seenFiles[filename] = true
			for _, decl := range file.Decls {
				fn, isFunc := decl.(*ast.FuncDecl)
				if !isFunc || fn.Body == nil {
					continue
				}
				shaper := shape.New(fileSet, pkg.TypesInfo, fn.Pos(), fn.End())
				for _, list := range listsOf(fn) {
					if len(list.stmts) < length {
						continue
					}
					tokens := make([][]shape.Token, len(list.stmts))
					for index, statement := range list.stmts {
						tokens[index] = shaper.Statement(statement)
					}
					for first := 0; first+length <= len(list.stmts); first++ {
						mapping, same := sameShape(want, tokens[first:first+length])
						if !same {
							continue
						}
						match := &extractRange{pkg: pkg, file: file, filename: filename, list: list, first: first, last: first + length - 1}
						candidates = append(candidates, candidate{
							match:   match,
							mapping: mapping,
							start:   offsetOf(fileSet, match.start()),
							end:     offsetOf(fileSet, match.textEnd()),
						})
					}
				}
			}
		}
	}
	slices.SortFunc(candidates, func(a, b candidate) int {
		if c := strings.Compare(a.match.filename, b.match.filename); c != 0 {
			return c
		}
		return a.start - b.start
	})

	taken := map[string][][2]int{
		target.filename: {{offsetOf(fileSet, target.start()), offsetOf(fileSet, target.textEnd())}},
	}
	overlaps := func(c candidate) bool {
		for _, span := range taken[c.match.filename] {
			if c.start < span[1] && span[0] < c.end {
				return true
			}
		}
		return false
	}
	contents := map[string][]byte{}
	replaced := 0
	for _, c := range candidates {
		if overlaps(c) {
			continue
		}
		qualifier, visible := callQualifier(edits, target, c.match, name)
		if !visible {
			continue
		}
		matchFlow, fits := matchFits(target, flow, c, name)
		if !fits {
			continue
		}
		content, cached := contents[c.match.filename]
		if !cached {
			var err error
			if content, err = os.ReadFile(c.match.filename); err != nil {
				return 0, err
			}
			contents[c.match.filename] = content
		}
		indent := indentOf(content, c.start)
		edits.replace(c.match.start(), c.match.textEnd(), extractCallSite(c.match, matchFlow, qualifier+name, indent))
		taken[c.match.filename] = append(taken[c.match.filename], [2]int{c.start, c.end})
		replaced++
	}
	return replaced, nil
}

// sameShape compares two token runs with locals matched one to one, returning the local mapping.
func sameShape(want, got [][]shape.Token) (map[any]any, bool) {
	forward, backward := map[any]any{}, map[any]any{}
	for index := range want {
		if len(want[index]) != len(got[index]) {
			return nil, false
		}
		for position, wanted := range want[index] {
			found := got[index][position]
			if (wanted.Local == nil) != (found.Local == nil) {
				return nil, false
			}
			if wanted.Local == nil {
				if wanted.Text != found.Text {
					return nil, false
				}
				continue
			}
			if known, seen := forward[wanted.Local]; seen && known != found.Local {
				return nil, false
			}
			if known, seen := backward[found.Local]; seen && known != wanted.Local {
				return nil, false
			}
			forward[wanted.Local], backward[found.Local] = found.Local, wanted.Local
		}
	}
	return forward, true
}

// callQualifier tells whether the new function, declared in target's file, can be called from match,
// and with which qualifier.
func callQualifier(edits *editSet, target, match *extractRange, name string) (string, bool) {
	targetTest := strings.HasSuffix(target.filename, "_test.go")
	matchTest := strings.HasSuffix(match.filename, "_test.go")
	switch {
	case strings.HasSuffix(target.pkg.PkgPath, "_test"):
		// A function of the external test package is visible only there.
		return "", match.pkg.PkgPath == target.pkg.PkgPath
	case match.pkg.PkgPath != target.pkg.PkgPath:
		// The external test package sees only exported names, and only through its import.
		if !token.IsExported(name) {
			return "", false
		}
		return qualifierFor(edits, match.pkg, match.file, target.pkg.PkgPath, target.pkg.Name), true
	case targetTest && !matchTest:
		return "", false
	}
	return "", true
}

// matchFits checks the conditions of a match (definition and rule 11) and returns its data flow.
func matchFits(target *extractRange, flow *rangeFlow, c candidate, name string) (*rangeFlow, bool) {
	match := c.match
	if checkGeneric(match) != nil || checkRange(match) != nil {
		return nil, false
	}
	matchFlow, err := analyze(match)
	if err != nil || checkForm(match, matchFlow) != "" || checkCallSiteNames(match, matchFlow) != nil {
		return nil, false
	}
	// Corresponding locals must have identical types.
	for from, to := range c.mapping {
		fromObject, isObject := from.(types.Object)
		toObject, isOther := to.(types.Object)
		if isObject != isOther || (isObject && typeKey(fromObject.Type()) != typeKey(toObject.Type())) {
			return nil, false
		}
	}
	targetResults, matchResults := target.frameSignature().Results(), match.frameSignature().Results()
	correspond := func(from, to []types.Object) bool {
		if len(from) != len(to) {
			return false
		}
		for index := range from {
			mapped, known := c.mapping[from[index]]
			if !known {
				// A named result read only by a bare return has no token; it corresponds by position.
				mapped = resultAt(targetResults, matchResults, from[index])
			}
			if mapped != any(to[index]) {
				return false
			}
		}
		return true
	}
	if !correspond(flow.inputs, matchFlow.inputs) || !correspond(flow.outputs, matchFlow.outputs) {
		return nil, false
	}
	if flow.declared != matchFlow.declared || flow.direct != matchFlow.direct || flow.returnedMode() != matchFlow.returnedMode() {
		return nil, false
	}
	if len(flow.returns) > 0 {
		if targetResults.Len() != matchResults.Len() {
			return nil, false
		}
		for index := 0; index < targetResults.Len(); index++ {
			if typeKey(targetResults.At(index).Type()) != typeKey(matchResults.At(index).Type()) {
				return nil, false
			}
		}
	}
	// The call must not be captured by a local of the match's function.
	if inner := match.pkg.Types.Scope().Innermost(match.start()); inner != nil {
		if _, object := inner.LookupParent(name, match.start()); object != nil && isLocalObject(object, match.holder()) {
			return nil, false
		}
	}
	return matchFlow, true
}

// resultAt maps a result variable of one frame to the result at the same index of another.
func resultAt(from, to *types.Tuple, object types.Object) any {
	for index := 0; index < from.Len() && index < to.Len(); index++ {
		if from.At(index) == object {
			return to.At(index)
		}
	}
	return nil
}

// isLocalObject reports whether object is declared inside holder.
func isLocalObject(object types.Object, holder *ast.FuncDecl) bool {
	return object.Pos().IsValid() && object.Pos() >= holder.Pos() && object.Pos() < holder.End()
}
