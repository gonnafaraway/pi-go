package agent

// Wire uses Pi's string representation of system messages while retaining
// typed blocks for tools and the Go API.
func (m *Message) Wire() any {
	if m == nil {
		return nil
	}
	if m.Summary != nil {
		return m.Summary
	}
	if m.ShellSource != nil {
		return m.ShellSource
	}
	if m.Role == "assistant" {
		// Pi reads usage.cost when resuming even if the gateway omitted usage.
		// Preserve missing usage internally for context and truncation estimates.
		if m.Usage == nil || m.Usage.Cost == nil {
			wire := *m
			var usage Usage
			if m.Usage != nil {
				usage = *m.Usage
			}
			usage.Cost = &Cost{}
			wire.Usage = &usage
			m = &wire
		}
		for i := range m.Content {
			b := &m.Content[i]
			if b.Type == "thinking" && b.Thinking == "" || b.Type == "text" && b.Text == "" {
				return m.wireAssistant()
			}
		}
	}
	if m.Role != "system" || len(m.Content) > 1 || len(m.Content) == 1 && m.Content[0].Type != "text" {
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

// Redacted thinking and unfinished text still carry the required string field.
func (m *Message) wireAssistant() any {
	blocks := make([]any, len(m.Content))
	for i := range m.Content {
		b := &m.Content[i]
		switch b.Type {
		case "thinking":
			blocks[i] = struct {
				*Block
				Thinking string `json:"thinking"`
			}{b, b.Thinking}
		case "text":
			blocks[i] = struct {
				*Block
				Text string `json:"text"`
			}{b, b.Text}
		default:
			blocks[i] = b
		}
	}
	return struct {
		*Message
		Content []any `json:"content"`
	}{m, blocks}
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
	if e.Message != nil && (e.Type == "message_start" || e.Type == "message_end") {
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
			Message     any       `json:"message,omitempty"`
			ToolResults []Message `json:"toolResults"`
		}{e, e.Message.Wire(), results}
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
