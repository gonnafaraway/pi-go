package agent

// Wire uses Pi's string representation of system messages while retaining
// typed blocks for tools and the Go API.
func (m *Message) Wire() any {
	if m != nil && m.Summary != nil {
		return m.Summary
	}
	if m != nil && m.ShellSource != nil {
		return m.ShellSource
	}
	if m == nil || m.Role != "system" || len(m.Content) > 1 || len(m.Content) == 1 && m.Content[0].Type != "text" {
		return m
	}
	var text string
	if len(m.Content) == 1 {
		text = m.Content[0].Text
	}
	return struct {
		*Message
		Content string `json:"content"`
	}{m, text}
}

// WireMessages returns a read-only view for immediate JSON encoding.
func WireMessages(messages []Message) []any {
	out := make([]any, len(messages))
	for i := range messages {
		out[i] = messages[i].Wire()
	}
	return out
}

// Wire selects the result type of a JSON event without changing the typed
// tool result exposed to Go consumers. Explicit false flags matter in RPC.
func (e Event) Wire() any {
	if e.Message != nil && e.Message.Role == "system" {
		return struct {
			Event
			Message any `json:"message"`
		}{e, e.Message.Wire()}
	}
	switch e.Type {
	case "message_update":
		return e.wireUpdate()
	case "agent_settled":
		return struct {
			Type    string `json:"type"`
			Aborted bool   `json:"aborted"`
		}{e.Type, e.Aborted}
	case "compaction_end":
		return struct {
			Event
			Result    *Compaction `json:"result,omitempty"`
			Aborted   bool        `json:"aborted"`
			WillRetry bool        `json:"willRetry"`
		}{e, e.Compaction, e.Aborted, e.WillRetry}
	case "agent_end":
		messages := WireMessages(e.Messages)
		return struct {
			Type      string `json:"type"`
			Messages  []any  `json:"messages"`
			WillRetry bool   `json:"willRetry"`
		}{e.Type, messages, e.WillRetry}
	case "turn_end":
		results := e.ToolResults
		if results == nil {
			results = []Message{}
		}
		return struct {
			Event
			ToolResults []Message `json:"toolResults"`
		}{e, results}
	default:
		return e
	}
}

// Each delta carries just the new fragment. Clients receive the complete
// message on message_end. SDK callers retain their full in-memory snapshots.
type wireDelta struct {
	Update
	ID       string `json:"id,omitempty"`
	ToolName string `json:"toolName,omitempty"`
}

type wireUsage struct {
	Usage
	Cost Cost `json:"cost"`
}

type wireMessageUpdate struct {
	Type  string    `json:"type"`
	Usage wireUsage `json:"usage"`
	Delta wireDelta `json:"assistantMessageEvent"`
}

func (e Event) wireUpdate() wireMessageUpdate {
	out := wireMessageUpdate{Type: e.Type}
	if update := e.AssistantMessageEvent; update != nil {
		out.Delta.Update = *update
		out.Delta.Partial = nil
	} else {
		out.Delta.Update = Update{Type: "text_delta", Delta: e.Delta}
	}
	message := e.Message
	if message == nil && e.AssistantMessageEvent != nil {
		message = e.AssistantMessageEvent.Partial
	}
	if message != nil {
		if message.Usage != nil {
			out.Usage.Usage = *message.Usage
			if message.Usage.Cost != nil {
				out.Usage.Cost = *message.Usage.Cost
			}
		}
		index := out.Delta.ContentIndex
		if out.Delta.Type == "toolcall_start" && index >= 0 && index < len(message.Content) {
			call := message.Content[index]
			if call.Type == "toolCall" {
				out.Delta.ID, out.Delta.ToolName = call.ID, call.Name
			}
		}
	}
	return out
}
