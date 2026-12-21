package session

import "github.com/gonnafaraway/pi-go/internal/api/domain/agent"

type TokenStats struct {
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheRead  int `json:"cacheRead"`
	CacheWrite int `json:"cacheWrite"`
	Total      int `json:"total"`
}
type Stats struct {
	SessionID         string     `json:"sessionId"`
	SessionFile       string     `json:"sessionFile,omitempty"`
	TotalMessages     int        `json:"totalMessages"`
	UserMessages      int        `json:"userMessages"`
	AssistantMessages int        `json:"assistantMessages"`
	ToolCalls         int        `json:"toolCalls"`
	ToolResults       int        `json:"toolResults"`
	Tokens            TokenStats `json:"tokens"`
	Cost              float64    `json:"cost"`
}

func (s *Stats) addUsage(u *agent.Usage) {
	if u == nil {
		return
	}
	s.Tokens.Input += u.Input
	s.Tokens.Output += u.Output
	s.Tokens.CacheRead += u.CacheRead
	s.Tokens.CacheWrite += u.CacheWrite
	s.Tokens.Total += u.Input + u.Output + u.CacheRead + u.CacheWrite
	if u.Cost != nil {
		s.Cost += u.Cost.Total
	}
}

func (s *Stats) AddMessage(m agent.Message) {
	s.TotalMessages++
	switch m.Role {
	case "user":
		s.UserMessages++
	case "assistant":
		s.AssistantMessages++
		for _, block := range m.Content {
			if block.Type == "toolCall" {
				s.ToolCalls++
			}
		}
		s.addUsage(m.Usage)
	case "toolResult":
		s.ToolResults++
		s.addUsage(m.Usage)
	}
}

// SaveUsage records charges for an attempt that must not be replayed as a reply.
func (l *Log) SaveUsage(usage *agent.Usage) error {
	current := l.Selection()
	return l.appendEntry(
		Entry{Type: "usage", Kind: "attempt", Provider: current.Provider, Model: current.ID, Usage: usage},
	)
}

// Stats accounts for all branches, including messages before compaction.
func (l *Log) Stats() Stats {
	s := Stats{SessionID: l.ID, SessionFile: l.Path}
	for _, e := range l.entries {
		switch e.Type {
		case "message":
			s.AddMessage(*e.Message)
		case "usage", "branch_summary", "compaction":
			s.addUsage(e.Usage)
		}
	}
	return s
}
