package agent

// SessionSummary identifies a conversation without disclosing journal paths or tool output.
type SessionSummary struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Count int    `json:"count"`
}
