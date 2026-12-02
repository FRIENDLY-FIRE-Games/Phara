package auth

import "slices"

type sequenceEdit struct {
	from, to    int
	replacement []string
}

func sequenceDiff(base, next []string) []sequenceEdit {
	prefix := 0
	for prefix < len(base) && prefix < len(next) && base[prefix] == next[prefix] {
		prefix++
	}
	base, next = base[prefix:], next[prefix:]
	for len(base) > 0 && len(next) > 0 && base[len(base)-1] == next[len(next)-1] {
		base, next = base[:len(base)-1], next[:len(next)-1]
	}
	if len(base)+len(next) == 0 {
		return nil
	}
	width := len(next) + 1
	// For very large changed ranges, keep both variants for review instead of allocating a large diff matrix.
	if len(base) == 0 || len(next) == 0 || len(base)+1 > 1_000_000/width {
		return []sequenceEdit{{prefix, prefix + len(base), next}}
	}
	lcs := make([]uint16, (len(base)+1)*width)
	for i := len(base) - 1; i >= 0; i-- {
		for j := len(next) - 1; j >= 0; j-- {
			if base[i] == next[j] {
				lcs[i*width+j] = 1 + lcs[(i+1)*width+j+1]
			} else {
				lcs[i*width+j] = max(lcs[(i+1)*width+j], lcs[i*width+j+1])
			}
		}
	}
	var edits []sequenceEdit
	for i, j := 0, 0; i < len(base) || j < len(next); {
		if i < len(base) && j < len(next) && base[i] == next[j] {
			i++
			j++
			continue
		}
		from, replacementFrom := i, j
		for i < len(base) || j < len(next) {
			if i < len(base) && j < len(next) && base[i] == next[j] {
				break
			}
			if j == len(next) || (i < len(base) && lcs[(i+1)*width+j] >= lcs[i*width+j+1]) {
				i++
			} else {
				j++
			}
		}
		edits = append(edits, sequenceEdit{prefix + from, prefix + i, next[replacementFrom:j]})
	}
	return edits
}

func editBefore(left, right sequenceEdit) bool {
	return left.to < right.from || (left.to == right.from && (left.from != left.to || right.from != right.to))
}

func mergeSequences(base, current, draft []string, resolve func([]string, []string, []string) []string) []string {
	left, right := sequenceDiff(base, current), sequenceDiff(base, draft)
	var result []string
	cursor := 0
	apply := func(edit sequenceEdit) {
		result = append(result, base[cursor:edit.from]...)
		result = append(result, edit.replacement...)
		cursor = edit.to
	}
	for len(left) > 0 || len(right) > 0 {
		switch {
		case len(right) == 0 || (len(left) > 0 && editBefore(left[0], right[0])):
			apply(left[0])
			left = left[1:]
		case len(left) == 0 || editBefore(right[0], left[0]):
			apply(right[0])
			right = right[1:]
		default:
			from, to := min(left[0].from, right[0].from), max(left[0].to, right[0].to)
			i, j := 1, 1
			for {
				oldI, oldJ := i, j
				for i < len(left) && left[i].from < to {
					to = max(to, left[i].to)
					i++
				}
				for j < len(right) && right[j].from < to {
					to = max(to, right[j].to)
					j++
				}
				if i == oldI && j == oldJ {
					break
				}
			}
			common := editRange(base, left[:i], from, to)
			own := editRange(base, right[:j], from, to)
			if !slices.Equal(common, own) {
				common = resolve(base[from:to], common, own)
			}
			apply(sequenceEdit{from, to, common})
			left, right = left[i:], right[j:]
		}
	}
	return append(result, base[cursor:]...)
}

func editRange(base []string, edits []sequenceEdit, from, to int) []string {
	var result []string
	for _, edit := range edits {
		result = append(result, base[from:edit.from]...)
		result = append(result, edit.replacement...)
		from = edit.to
	}
	return append(result, base[from:to]...)
}
