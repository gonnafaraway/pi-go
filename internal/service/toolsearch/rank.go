// Package toolsearch ranks and progressively declares indirect tools.
package toolsearch

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
)

func words(s string) []string {
	return strings.FieldsFunc(
		strings.ToLower(s),
		func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) },
	)
}

// Rank combines BM25 over names and descriptions with a boost for exact names.
func Rank(tools []agent.Tool, query, namespace string, limit int) []agent.Tool {
	type doc struct {
		tool  agent.Tool
		freq  map[string]int
		size  int
		score float64
	}
	var docs []doc
	df := map[string]int{}
	sum := 0
	namespace = strings.ReplaceAll(strings.TrimPrefix(namespace, "mcp__"), "-", "_")
	for _, t := range tools {
		if namespace != "" && !strings.HasPrefix(t.Name, "mcp__"+namespace+"__") {
			continue
		}
		terms := words(t.Name + " " + t.Name + " " + t.Description)
		d := doc{tool: t, freq: map[string]int{}, size: len(terms)}
		for _, term := range terms {
			if d.freq[term] == 0 {
				df[term]++
			}
			d.freq[term]++
		}
		docs = append(docs, d)
		sum += len(terms)
	}
	if len(docs) == 0 {
		return []agent.Tool{}
	}
	avg := float64(max(sum, 1)) / float64(len(docs))
	q := words(query)
	for i := range docs {
		d := &docs[i]
		if len(q) == 0 && namespace != "" {
			d.score = 1
		}
		for _, term := range q {
			tf := float64(d.freq[term])
			idf := math.Log(1 + (float64(len(docs)-df[term])+.5)/(float64(df[term])+.5))
			d.score += idf * tf * 2.2 / (tf + 1.2*(.25+.75*float64(d.size)/avg))
		}
		if strings.EqualFold(d.tool.Name, query) {
			d.score += 100
		} else if strings.Contains(strings.ToLower(d.tool.Name), strings.ToLower(query)) {
			d.score++
		}
	}
	slices.SortStableFunc(docs, func(a, b doc) int { return cmp.Compare(b.score, a.score) })
	if limit <= 0 {
		limit = 8
	}
	result := []agent.Tool{}
	for _, d := range docs {
		if len(result) >= limit || d.score == 0 {
			break
		}
		result = append(result, d.tool)
	}
	return result
}
