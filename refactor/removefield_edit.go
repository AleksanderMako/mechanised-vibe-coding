package refactor

import (
	"bytes"
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"slices"
)

// byteRange is the bytes [start, end) of a file that a deletion removes.
type byteRange struct {
	start int
	end   int
}

// deletions turns every deleting use into a byte range removal; ranges inside another removed range are dropped.
func (p *fieldPlan) deletions() (*editSet, error) {
	fileSet := p.work.fileSet
	contents := map[string][]byte{}
	ranges := map[string][]byteRange{}
	for _, use := range p.uses {
		if use.node == nil {
			continue
		}
		content, cached := contents[use.File]
		if !cached {
			read, err := os.ReadFile(use.File)
			if err != nil {
				return nil, fmt.Errorf("refactor: %w", err)
			}
			content, contents[use.File] = read, read
		}
		var removed byteRange
		switch use.Action {
		case actionDeleteField:
			removed = fieldRange(fileSet, content, use.node.(*ast.Field), use.removedName)
		case actionDeleteElement:
			removed = elementRange(fileSet, content, use.lit, use.index)
		case actionDeleteStatement:
			removed = statementRange(fileSet, content, use.file, use.node)
		default:
			continue
		}
		ranges[use.File] = append(ranges[use.File], removed)
	}
	edits := newEditSet(fileSet)
	for file, fileRanges := range ranges {
		// Outermost first, so a literal element inside a deleted statement goes with the statement.
		slices.SortFunc(fileRanges, func(a, b byteRange) int {
			return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(b.end, a.end))
		})
		coveredUntil := -1
		for _, removed := range fileRanges {
			if removed.end <= coveredUntil {
				continue
			}
			edits.replaceOffsets(file, removed.start, removed.end, "")
			coveredUntil = max(coveredUntil, removed.end)
		}
	}
	return edits, nil
}

// fieldRange is the removed name of a multi name field, or the whole field with its comments (rule 3).
func fieldRange(fileSet *token.FileSet, content []byte, field *ast.Field, removedName *ast.Ident) byteRange {
	if len(field.Names) > 1 {
		index := slices.Index(field.Names, removedName)
		if index < len(field.Names)-1 {
			return byteRange{offsetOf(fileSet, removedName.Pos()), offsetOf(fileSet, field.Names[index+1].Pos())}
		}
		return byteRange{offsetOf(fileSet, field.Names[index-1].End()), offsetOf(fileSet, removedName.End())}
	}
	start, end := field.Pos(), field.End()
	if field.Doc != nil {
		start = field.Doc.Pos()
	}
	if field.Comment != nil {
		end = field.Comment.End()
	}
	return lineOrText(content, offsetOf(fileSet, start), offsetOf(fileSet, end))
}

// elementRange is a literal element with the comma that keeps the literal well formed (rule 4).
func elementRange(fileSet *token.FileSet, content []byte, literal *ast.CompositeLit, index int) byteRange {
	element := literal.Elts[index]
	start, end := offsetOf(fileSet, element.Pos()), offsetOf(fileSet, element.End())
	comma := skipSpaces(content, end)
	if comma < len(content) && content[comma] == ',' {
		afterComma := comma + 1
		lineStart, lineEnd := lineStartOf(content, start), lineEndOf(content, afterComma)
		rest := bytes.TrimSpace(content[afterComma:lineEnd])
		if isBlank(content[lineStart:start]) && (len(rest) == 0 || bytes.HasPrefix(rest, []byte("//"))) {
			return byteRange{lineStart, includeNewline(content, lineEnd)}
		}
		return byteRange{start, skipSpaces(content, afterComma)}
	}
	// The last element without a trailing comma takes the comma before it.
	if index > 0 {
		return byteRange{offsetOf(fileSet, literal.Elts[index-1].End()), end}
	}
	return byteRange{start, end}
}

// statementRange is the statement with its line comment (rule 5).
func statementRange(fileSet *token.FileSet, content []byte, file *ast.File, statement ast.Node) byteRange {
	end := statement.End()
	line := fileSet.Position(end).Line
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if comment.Pos() >= end && fileSet.Position(comment.Pos()).Line == line {
				end = comment.End()
			}
		}
	}
	return lineOrText(content, offsetOf(fileSet, statement.Pos()), offsetOf(fileSet, end))
}

// lineOrText widens [start, end) to whole lines when nothing else shares them,
// otherwise takes a following semicolon so a one line list stays well formed.
func lineOrText(content []byte, start, end int) byteRange {
	lineStart, lineEnd := lineStartOf(content, start), lineEndOf(content, end)
	if isBlank(content[lineStart:start]) && isBlank(content[end:lineEnd]) {
		return byteRange{lineStart, includeNewline(content, lineEnd)}
	}
	next := skipSpaces(content, end)
	if next < len(content) && content[next] == ';' {
		return byteRange{start, skipSpaces(content, next+1)}
	}
	return byteRange{start, end}
}

// lineStartOf returns the offset of the first byte of the line holding offset.
func lineStartOf(content []byte, offset int) int {
	return bytes.LastIndexByte(content[:offset], '\n') + 1
}

// lineEndOf returns the offset of the newline ending the line holding offset, or the file length.
func lineEndOf(content []byte, offset int) int {
	index := bytes.IndexByte(content[offset:], '\n')
	if index < 0 {
		return len(content)
	}
	return offset + index
}

// includeNewline moves past the newline at lineEnd when there is one.
func includeNewline(content []byte, lineEnd int) int {
	if lineEnd < len(content) {
		return lineEnd + 1
	}
	return lineEnd
}

// skipSpaces returns the first offset from offset that is not a space or tab.
func skipSpaces(content []byte, offset int) int {
	for offset < len(content) && (content[offset] == ' ' || content[offset] == '\t') {
		offset++
	}
	return offset
}

// isBlank reports whether text holds only white space.
func isBlank(text []byte) bool {
	return len(bytes.TrimSpace(text)) == 0
}
