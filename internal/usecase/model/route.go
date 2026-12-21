package model

import (
	"strings"
	"unicode/utf8"
)

// LargePrompt is a deterministic routing heuristic. No text leaves the
// process to classify a request.
func LargePrompt(text string, images int) bool {
	return images >= 2 || utf8.RuneCountInString(text) >= 4096 || strings.Count(text, "\n") >= 100
}
