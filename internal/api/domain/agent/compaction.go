package agent

import (
	"encoding/json"
	"slices"
	"strings"
)

// ContextSummary preserves the original session message for RPC while
// providers receive the summary as a user message.
type ContextSummary struct {
	Role         string             `json:"role"`
	Summary      string             `json:"summary"`
	Timestamp    int64              `json:"timestamp"`
	FromID       string             `json:"fromId,omitempty"`
	TokensBefore *int               `json:"tokensBefore,omitempty"`
	Files        *CompactionDetails `json:"-"`
}

type CompactionDetails struct {
	ReadFiles     []string `json:"readFiles"`
	ModifiedFiles []string `json:"modifiedFiles"`
}

// Compaction also holds a snapshot of retained turns for local renderers.
// Kept is deliberately excluded from JSON to avoid replaying the transcript.
type Compaction struct {
	Details              *CompactionDetails `json:"details,omitempty"`
	Kept                 []Message          `json:"-"`
	Summary              string             `json:"summary"`
	FirstKeptEntryID     string             `json:"firstKeptEntryId"`
	TokensBefore         int                `json:"tokensBefore"`
	EstimatedTokensAfter int                `json:"estimatedTokensAfter"`
	Usage                *Usage             `json:"usage,omitempty"`
}

// CompactedFiles carries file operations across summaries. A later write
// moves the path from the read-only list into the modified list.
func CompactedFiles(messages []Message) CompactionDetails {
	modified := make(map[string]bool)
	for _, m := range messages {
		if m.Summary != nil && m.Summary.Files != nil {
			for _, name := range m.Summary.Files.ReadFiles {
				modified[name] = false
			}
			for _, name := range m.Summary.Files.ModifiedFiles {
				modified[name] = true
			}
		}
		if m.Role != "assistant" {
			continue
		}
		for _, b := range m.Content {
			if b.Type != "toolCall" || (b.Name != "read" && b.Name != "write" && b.Name != "edit") {
				continue
			}
			var args struct {
				Path string `json:"path"`
			}
			if json.Unmarshal(b.Arguments, &args) == nil && args.Path != "" {
				modified[args.Path] = modified[args.Path] || b.Name != "read"
			}
		}
	}
	files := CompactionDetails{ReadFiles: []string{}, ModifiedFiles: []string{}}
	for path, changed := range modified {
		if changed {
			files.ModifiedFiles = append(files.ModifiedFiles, path)
		} else {
			files.ReadFiles = append(files.ReadFiles, path)
		}
	}
	slices.Sort(files.ReadFiles)
	slices.Sort(files.ModifiedFiles)
	return files
}

func (d CompactionDetails) Suffix() string {
	var suffix string
	if len(d.ReadFiles) > 0 {
		suffix += "\n\n<read-files>\n" + strings.Join(d.ReadFiles, "\n") + "\n</read-files>"
	}
	if len(d.ModifiedFiles) > 0 {
		suffix += "\n\n<modified-files>\n" + strings.Join(d.ModifiedFiles, "\n") + "\n</modified-files>"
	}
	return suffix
}
