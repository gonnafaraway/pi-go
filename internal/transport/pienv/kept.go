package pienv

import (
	"context"
	"encoding/json"
	"slices"
)

// TerminalKeep isolates a terminal by scope and optionally stores an application tag.
type TerminalKeep struct {
	Scope string          `json:"scope"`
	Tag   json.RawMessage `json:"tag,omitempty"`
}

type AttachTerminalOptions struct {
	Scope, ID string
	From      int64
	OnData    func(data []byte, offset int64)
}

// TerminalAttached records the replay window. Offsets count raw bytes, not runes.
type TerminalAttached struct {
	From    int64 `json:"from"`
	Skipped int64 `json:"skipped"`
	End     int64 `json:"end"`
	Cols    int   `json:"cols"`
	Rows    int   `json:"rows"`
}

type KeptTerminal struct {
	ID        string          `json:"id"`
	PID       int             `json:"pid"`
	Tag       json.RawMessage `json:"tag"`
	Cols      int             `json:"cols"`
	Rows      int             `json:"rows"`
	StartedAt int64           `json:"startedAt"`
	End       int64           `json:"end"`
	ExitCode  *int            `json:"exitCode"`
}

func (c *Connection) requireKept() error {
	if !slices.Contains(c.Hello.Features, "keptPty") {
		return &Error{Code: "not_supported", Message: "daemon does not support kept terminals"}
	}
	return nil
}

// AttachTerminal replays available output from the requested offset, then follows live output.
func (c *Connection) AttachTerminal(ctx context.Context, o AttachTerminalOptions) (*Terminal, error) {
	if err := c.requireKept(); err != nil {
		return nil, err
	}
	params := object{"scope": o.Scope, "id": o.ID, "from": o.From}
	return c.startAttachment(ctx, "ptyAttach", o.Scope, params, o.OnData)
}

// ListTerminals returns running and finished programs, oldest first.
func (c *Connection) ListTerminals(ctx context.Context, scope string) ([]KeptTerminal, error) {
	if err := c.requireKept(); err != nil {
		return nil, err
	}
	var reply struct{ Terminals []KeptTerminal }
	_, err := c.Call(ctx, "ptyList", object{"scope": scope}, nil, &reply, nil)
	return reply.Terminals, err
}

// CloseTerminal waits for the kept program to end and discards its recording.
func (c *Connection) CloseTerminal(ctx context.Context, scope, id string) error {
	if err := c.requireKept(); err != nil {
		return err
	}
	_, err := c.Call(ctx, "ptyClose", object{"scope": scope, "id": id}, nil, nil, nil)
	return err
}
