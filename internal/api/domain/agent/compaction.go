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

// Wire selects the result type of a JSON event without changing the typed
// tool result exposed to Go consumers. Explicit false flags matter in RPC.
func (e Event) Wire() any {
	switch e.Type {
	case "compaction_end":
		return struct {
			Event
			Result    *Compaction `json:"result,omitempty"`
			Aborted   bool        `json:"aborted"`
			WillRetry bool        `json:"willRetry"`
		}{e, e.Compaction, e.Aborted, e.WillRetry}
	case "agent_end":
		return struct {
			Event
			WillRetry bool `json:"willRetry"`
		}{e, e.WillRetry}
	default:
		return e
	}
}
