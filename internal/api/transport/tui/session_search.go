package tui

import (
	"regexp"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

// Keep large message strings out of the per-keystroke normalization path.
type sessionChoice struct {
	info                    session.Info
	row                     treeRow
	name, dir, id, messages string
	normalized              string
}

func (c *sessionChoice) phraseText() string {
	if c.normalized == "" && c.messages != "" {
		c.normalized = strings.Join(strings.Fields(c.messages), " ")
	}
	return c.normalized
}

type sessionQuery struct {
	expression     *regexp.Regexp
	invalid        bool
	words, phrases []string
}

func parseSessionQuery(text string) sessionQuery {
	text = strings.TrimSpace(text)
	if pattern, ok := strings.CutPrefix(text, "re:"); ok {
		pattern = strings.TrimSpace(pattern)
		re, err := regexp.Compile("(?i)" + pattern)
		return sessionQuery{expression: re, invalid: err != nil || pattern == ""}
	}
	text = strings.ToLower(text)
	if strings.Count(text, `"`)%2 != 0 {
		return sessionQuery{words: strings.Fields(text)}
	}
	var q sessionQuery
	for i, part := range strings.Split(text, `"`) {
		words := strings.Fields(part)
		if i%2 == 0 {
			q.words = append(q.words, words...)
		} else if len(words) > 0 {
			q.phrases = append(q.phrases, strings.Join(words, " "))
		}
	}
	return q
}

func subsequence(query, field string) bool {
	for _, r := range query {
		_, rest, ok := strings.Cut(field, string(r))
		if !ok {
			return false
		}
		field = rest
	}
	return true
}

const (
	nameTier = iota
	textTier
	fuzzyTier
)

func (q sessionQuery) score(c *sessionChoice) (int, bool) {
	if q.invalid {
		return 0, false
	}
	if re := q.expression; re != nil {
		if re.MatchString(c.info.Name) {
			return nameTier, true
		}
		return textTier, re.MatchString(c.info.ID) || re.MatchString(c.info.CWD) || re.MatchString(c.info.Messages)
	}
	var score int
	for _, word := range q.words {
		switch {
		case strings.Contains(c.name, word):
			score += nameTier
		case strings.Contains(c.id, word) || strings.Contains(c.dir, word) || strings.Contains(c.messages, word):
			score += textTier
		case subsequence(word, c.name) || subsequence(word, c.dir):
			score += fuzzyTier
		default:
			return 0, false
		}
	}
	for _, phrase := range q.phrases {
		switch {
		case strings.Contains(strings.Join(strings.Fields(c.name), " "), phrase):
			score += nameTier
		case strings.Contains(c.id, phrase) || strings.Contains(strings.Join(strings.Fields(c.dir), " "), phrase) || strings.Contains(c.phraseText(), phrase):
			score += textTier
		default:
			return 0, false
		}
	}
	return score, true
}
