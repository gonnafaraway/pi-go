package filesearch

import (
	"cmp"
	"context"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"

	"golang.org/x/text/unicode/norm"
)

type rankedPath struct {
	match             SearchMatch
	tier, cost, score int
}

func compareRank(a, b rankedPath) int {
	if a.tier == b.tier && a.tier >= 2 && a.score != b.score {
		return cmp.Compare(a.score, b.score)
	}
	return cmp.Or(
		cmp.Compare(a.tier, b.tier),
		cmp.Compare(a.cost, b.cost),
		cmp.Compare(a.score, b.score),
		strings.Compare(a.match.Path, b.match.Path),
	)
}

func foldRune(r rune) rune {
	if r > 127 {
		for _, base := range norm.NFD.String(string(r)) {
			r = base
			break
		}
	}
	return unicode.ToLower(r)
}

func wordMatch(text []rune, word string) ([]int, int, bool) {
	exact := strings.HasPrefix(word, "'")
	prefix := strings.HasPrefix(word, "^")
	suffix := strings.HasSuffix(word, "$")
	if exact || prefix {
		word = word[1:]
	}
	if suffix {
		word = strings.TrimSuffix(word, "$")
	}
	needle := []rune(word)
	if len(needle) == 0 {
		return nil, 0, true
	}
	if len(needle) > len(text) {
		return nil, 0, false
	}
	for i, r := range needle {
		needle[i] = foldRune(r)
	}
	if exact || prefix || suffix {
		for start := 0; start+len(needle) <= len(text); start++ {
			if prefix && start != 0 {
				break
			}
			if suffix && start+len(needle) != len(text) {
				continue
			}
			i := 0
			for i < len(needle) && foldRune(text[start+i]) == needle[i] {
				i++
			}
			if i == len(needle) {
				marks := make([]int, i)
				for j := range marks {
					marks[j] = start + j
				}
				return marks, 0, true
			}
		}
		return nil, 0, false
	}
	var marks []int
	for i, r := range text {
		if foldRune(r) == needle[len(marks)] {
			marks = append(marks, i)
			if len(marks) == len(needle) {
				break
			}
		}
	}
	if len(marks) != len(needle) {
		return nil, 0, false
	}
	// Prefer a new path component or a camel-case boundary to a mid-word match.
	boundary := func(i int) bool {
		return i == 0 || !unicode.IsLetter(text[i-1]) || unicode.IsUpper(text[i]) && unicode.IsLower(text[i-1])
	}
	for k := len(marks) - 1; k >= 0; k-- {
		if boundary(marks[k]) || k > 0 && marks[k] == marks[k-1]+1 {
			continue
		}
		end := len(text)
		if k+1 < len(marks) {
			end = marks[k+1]
		}
		for j := marks[k] + 1; j < end; j++ {
			if foldRune(text[j]) == needle[k] && boundary(j) {
				marks[k] = j
				break
			}
		}
	}
	score := 0
	for k, i := range marks {
		if !boundary(i) && (k == 0 || marks[k-1]+1 != i) {
			score += 12
		}
		if k > 0 {
			score += min(i-marks[k-1]-1, 6)
		}
	}
	return marks, score, true
}

func pathMatch(text string, words []string) ([]int, int, bool) {
	chars := []rune(text)
	var marks []int
	score := 0
	for _, word := range words {
		term, negative := strings.CutPrefix(word, "!")
		if negative && !strings.HasPrefix(term, "^") && !strings.HasSuffix(term, "$") {
			term = "'" + term
		}
		positions, penalty, ok := wordMatch(chars, term)
		if negative == ok {
			return nil, 0, false
		}
		if !negative {
			marks = append(marks, positions...)
			score += penalty
		}
	}
	slices.Sort(marks)
	return slices.Compact(marks), score, true
}

func highlights(scope, base, matched string, positions []int) []int {
	var marks []int
	offset := 0
	for _, r := range scope {
		marks = append(marks, offset)
		offset += utf16.RuneLen(r)
	}
	for _, r := range base {
		offset += utf16.RuneLen(r)
	}
	i := 0
	for _, r := range matched {
		if len(positions) == 0 {
			break
		}
		if i == positions[0] {
			marks = append(marks, offset)
			positions = positions[1:]
		}
		offset += utf16.RuneLen(r)
		i++
	}
	return marks
}

func rankPaths(ctx, life context.Context, items []indexedPath, scope, rest string, limit int) ([]SearchMatch, error) {
	words := strings.Fields(rest)
	word := strings.ToLower(rest)
	best := make([]rankedPath, 0, limit+1)
	folder := ""
	for i, item := range items {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if err := life.Err(); err != nil {
				return nil, err
			}
		}
		below, ok := strings.CutPrefix(item.path, scope)
		if !ok || below == "" {
			continue
		}
		name := path.Base(below)
		entry := rankedPath{match: SearchMatch{Path: item.path, Dir: item.dir}, cost: item.cost}
		if len(words) == 0 {
			if name != below {
				continue
			}
			if !item.dir {
				entry.tier++
			}
			if strings.HasPrefix(name, ".") {
				entry.tier += 2
			}
			entry.match.Marks = highlights(scope, "", "", nil)
		} else {
			matched, base := name, strings.TrimSuffix(below, name)
			positions, score, found := pathMatch(name, words)
			entry.tier = 2
			if !found {
				if name == below {
					continue
				}
				if _, _, parentMatch := pathMatch(strings.TrimSuffix(base, "/"), words); parentMatch {
					continue
				}
				matched, base = below, ""
				positions, score, found = pathMatch(below, words)
				if !found {
					continue
				}
				entry.tier = 3
			}
			lower := strings.ToLower(name)
			if strings.HasPrefix(lower, word) {
				entry.tier = 0
				if item.dir && lower == word {
					if folder != "" {
						entry.tier = 4
					} else {
						folder = item.path
					}
				}
				if lower != word && strings.TrimSuffix(lower, path.Ext(lower)) != word {
					score++
				}
			} else if strings.Contains(lower, word) {
				entry.tier = 1
			}
			entry.score = score
			entry.match.Marks = highlights(scope, base, matched, positions)
		}
		pos, _ := slices.BinarySearchFunc(best, entry, compareRank)
		if pos < limit {
			best = slices.Insert(best, pos, entry)
			if len(best) > limit {
				best = best[:limit]
			}
		}
	}
	result := make([]SearchMatch, 0, len(best))
	for _, entry := range best {
		result = append(result, entry.match)
	}
	return result, nil
}
