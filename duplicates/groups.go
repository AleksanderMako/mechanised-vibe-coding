package duplicates

import (
	"context"
	"sort"
	"strconv"
	"strings"
)

// window is one candidate range: statements start to start+length-1 of lists[list].
type window struct {
	list  int
	start int
}

// span is the byte extent of a reported range, used to tell whether a shorter range lies inside it.
type span struct {
	start int
	end   int
}

// findGroups returns the maximal groups of at least minStatements statements, unsorted.
func findGroups(ctx context.Context, lists []*statementList, minStatements int) ([]Group, error) {
	assignSelfIDs(lists)
	shapesByLength, err := repeatedShapes(ctx, lists, minStatements)
	if err != nil {
		return nil, err
	}
	lengths := make([]int, 0, len(shapesByLength))
	for length := range shapesByLength {
		lengths = append(lengths, length)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(lengths)))
	groups := []Group{}
	covered := map[string][]span{} // file -> spans of reported ranges
	for _, length := range lengths {
		for _, selected := range orderedShapes(lists, shapesByLength[length], length) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if allCovered(lists, selected, length, covered) {
				continue
			}
			group := Group{Statements: length}
			for _, occurrence := range selected {
				list := lists[occurrence.list]
				last := occurrence.start + length - 1
				group.Ranges = append(group.Ranges, Range{
					Package:    list.pkgPath,
					File:       list.file,
					Function:   list.function,
					Test:       list.test,
					StartLine:  list.lines[occurrence.start][0],
					EndLine:    list.lines[last][1],
					Statements: length,
				})
				covered[list.file] = append(covered[list.file], span{start: list.starts[occurrence.start], end: list.ends[last]})
			}
			groups = append(groups, group)
		}
	}
	return groups, nil
}

// orderedShapes returns the non-overlapping occurrences of every shape of one length that occurs
// at least twice, the shape spanning more source bytes first so an outer list's group is chosen
// before a group in a block it contains; ties are broken by shape for determinism.
func orderedShapes(lists []*statementList, shapes map[string][]window, length int) [][]window {
	type candidate struct {
		key      string
		bytes    int
		selected []window
	}
	var candidates []candidate
	for key, windows := range shapes {
		selected := withoutOverlap(windows, length)
		if len(selected) < 2 {
			continue
		}
		bytes := 0
		for _, occurrence := range selected {
			list := lists[occurrence.list]
			bytes += list.ends[occurrence.start+length-1] - list.starts[occurrence.start]
		}
		candidates = append(candidates, candidate{key: key, bytes: bytes, selected: selected})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].bytes != candidates[j].bytes {
			return candidates[i].bytes > candidates[j].bytes
		}
		return candidates[i].key < candidates[j].key
	})
	ordered := make([][]window, len(candidates))
	for index, chosen := range candidates {
		ordered[index] = chosen.selected
	}
	return ordered
}

// assignSelfIDs numbers each statement's shape with its locals numbered within the statement alone;
// equal ranges always have pairwise equal statement ids, so the ids prune candidates cheaply.
func assignSelfIDs(lists []*statementList) {
	ids := map[string]int{}
	for _, list := range lists {
		list.selfIDs = make([]int, len(list.tokens))
		for index := range list.tokens {
			key := shapeKey(list, index, 1)
			id, known := ids[key]
			if !known {
				id = len(ids)
				ids[key] = id
			}
			list.selfIDs[index] = id
		}
	}
}

// repeatedShapes returns, per range length, every shape that occurs at two or more windows
// (overlapping windows included), keyed by the full shape.
func repeatedShapes(ctx context.Context, lists []*statementList, minStatements int) (map[int]map[string][]window, error) {
	var current []window
	for index, list := range lists {
		for start := 0; start+minStatements <= len(list.tokens); start++ {
			current = append(current, window{list: index, start: start})
		}
	}
	result := map[int]map[string][]window{}
	for length := minStatements; len(current) > 0; length++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		buckets := map[string][]window{}
		for _, candidate := range current {
			key := idKey(lists[candidate.list].selfIDs[candidate.start : candidate.start+length])
			buckets[key] = append(buckets[key], candidate)
		}
		var next []window
		shapes := map[string][]window{}
		for _, bucket := range buckets {
			if len(bucket) < 2 {
				continue
			}
			for _, candidate := range bucket {
				key := shapeKey(lists[candidate.list], candidate.start, length)
				shapes[key] = append(shapes[key], candidate)
				// A longer range can only repeat when its prefix of this length does.
				if candidate.start+length < len(lists[candidate.list].tokens) {
					next = append(next, candidate)
				}
			}
		}
		for key, windows := range shapes {
			if len(windows) < 2 {
				delete(shapes, key)
			}
		}
		if len(shapes) > 0 {
			result[length] = shapes
		}
		current = next
	}
	return result, nil
}

// idKey encodes a run of statement ids as a map key.
func idKey(ids []int) string {
	var builder strings.Builder
	for _, id := range ids {
		builder.WriteString(strconv.Itoa(id))
		builder.WriteByte(',')
	}
	return builder.String()
}

// shapeKey is the shape of length statements from start: fixed text as is, local objects
// numbered _N by first occurrence within the range.
func shapeKey(list *statementList, start, length int) string {
	numbers := map[any]int{}
	var builder strings.Builder
	for index := start; index < start+length; index++ {
		for _, piece := range list.tokens[index] {
			if piece.Local == nil {
				builder.WriteString(piece.Text)
			} else {
				number, known := numbers[piece.Local]
				if !known {
					number = len(numbers)
					numbers[piece.Local] = number
				}
				builder.WriteString("_" + strconv.Itoa(number))
			}
			builder.WriteByte(0)
		}
		builder.WriteByte(1)
	}
	return builder.String()
}

// withoutOverlap orders the windows by list and start and keeps them left to right
// so that no two kept windows of one list overlap.
func withoutOverlap(windows []window, length int) []window {
	sorted := append([]window(nil), windows...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].list != sorted[j].list {
			return sorted[i].list < sorted[j].list
		}
		return sorted[i].start < sorted[j].start
	})
	var kept []window
	for _, candidate := range sorted {
		if len(kept) > 0 {
			previous := kept[len(kept)-1]
			if previous.list == candidate.list && candidate.start < previous.start+length {
				continue
			}
		}
		kept = append(kept, candidate)
	}
	return kept
}

// allCovered reports whether every window overlaps a range of an already chosen group,
// in which case the shape adds nothing (definition of group, rule 5).
func allCovered(lists []*statementList, windows []window, length int, covered map[string][]span) bool {
	for _, occurrence := range windows {
		list := lists[occurrence.list]
		start, end := list.starts[occurrence.start], list.ends[occurrence.start+length-1]
		overlaps := false
		for _, chosen := range covered[list.file] {
			if chosen.start < end && start < chosen.end {
				overlaps = true
				break
			}
		}
		if !overlaps {
			return false
		}
	}
	return true
}
