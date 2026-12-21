package chat

import (
	"context"
	"encoding/json"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// SessionEvent is delivered while the conversation is idle. A before event
// observes the outgoing journal. A start event observes the newly bound one.
type SessionEvent struct {
	Type                string
	Reason              string
	TargetSessionFile   string
	PreviousSessionFile string
	EntryID             string
	Position            string
	Preparation         *TreePreparation
	Tree                *TreeChange
}

// Journal entries retain provider and extension fields when sent to the
// extension runtime. The chat only interprets the returned decision.
type TreePreparation struct {
	TargetID           string  `json:"targetId"`
	OldLeafID          *string `json:"oldLeafId"`
	CommonAncestorID   *string `json:"commonAncestorId"`
	EntriesToSummarize any     `json:"entriesToSummarize"`
	UserWantsSummary   bool    `json:"userWantsSummary"`
	CustomInstructions string  `json:"customInstructions,omitempty"`
}

type TreeChange struct {
	OldLeafID, NewLeafID *string
	SummaryEntry         json.Marshaler
	FromExtension        bool
}

type SessionDecision struct {
	Cancel              bool
	CustomInstructions  *string
	ReplaceInstructions bool
	Label               string
	Summary             *ExtensionSummary
}

type ExtensionSummary struct {
	Summary string
	Details json.RawMessage
	Usage   *agent.Usage
}

type SessionHandler func(context.Context, SessionEvent) SessionDecision

func (c *Chat) SetSessionHandler(handler SessionHandler) {
	c.sessionHandler = handler
}

func (c *Chat) HasSessionHandler() bool {
	return c.sessionHandler != nil
}

func (c *Chat) SessionEvent(ctx context.Context, event SessionEvent) SessionDecision {
	if c.sessionHandler == nil {
		return SessionDecision{}
	}
	return c.sessionHandler(ctx, event)
}

func (c *Chat) BeforeSwitch(ctx context.Context, reason, target string) bool {
	return c.SessionEvent(ctx, SessionEvent{
		Type: "session_before_switch", Reason: reason, TargetSessionFile: target,
	}).Cancel
}

func (c *Chat) BeforeFork(ctx context.Context, entryID string, clone bool, leaf *string) bool {
	return c.SessionEvent(ctx, ForkEvent(entryID, clone, leaf)).Cancel
}

func ForkEvent(entryID string, clone bool, leaf *string) SessionEvent {
	position := "before"
	if clone {
		position = "at"
		if leaf != nil {
			entryID = *leaf
		}
	}
	return SessionEvent{Type: "session_before_fork", EntryID: entryID, Position: position}
}

func (c *Chat) ShutdownSession(ctx context.Context, reason, target string) {
	c.SessionEvent(ctx, SessionEvent{Type: "session_shutdown", Reason: reason, TargetSessionFile: target})
}

func (c *Chat) StartSession(ctx context.Context, reason, previous string) {
	c.SessionEvent(ctx, SessionEvent{Type: "session_start", Reason: reason, PreviousSessionFile: previous})
}
