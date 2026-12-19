package agent

// Compaction also holds a snapshot of retained turns for local renderers.
// Kept is deliberately excluded from JSON to avoid replaying the transcript.
type Compaction struct {
	Kept                 []Message `json:"-"`
	Summary              string    `json:"summary"`
	FirstKeptEntryID     string    `json:"firstKeptEntryId"`
	TokensBefore         int       `json:"tokensBefore"`
	EstimatedTokensAfter int       `json:"estimatedTokensAfter"`
	Usage                *Usage    `json:"usage,omitempty"`
}
