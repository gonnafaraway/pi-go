package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"time"
)

// A progress token belongs to one tool call. Timers never outlive their call
// or supersede a caller's earlier deadline.
type request struct {
	Version string `json:"jsonrpc"`
	ID      int64  `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  object `json:"params,omitempty"`
	timer   *time.Timer
	timeout time.Duration
}

type response struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
	Result json.RawMessage
	Error  *struct{ Message string }
}

func matchesID(raw json.RawMessage, id int64) bool {
	want := strconv.FormatInt(id, 10)
	return string(raw) == want || string(raw) == `"`+want+`"`
}

func (call *request) accept(msg response, dst any) (bool, error) {
	if msg.Method != "" {
		if msg.ID == nil && msg.Method == "notifications/progress" && call.Method == "tools/call" && call.timer != nil {
			var update struct {
				ProgressToken json.RawMessage
				Progress      *float64
			}
			if json.Unmarshal(msg.Params, &update) == nil && update.Progress != nil &&
				matchesID(update.ProgressToken, call.ID) {
				call.timer.Reset(call.timeout)
			}
		}
		return false, nil
	}
	if !matchesID(msg.ID, call.ID) {
		return false, nil
	}
	if msg.Error != nil {
		return false, &rejection{call.Method, msg.Error.Message}
	}
	return true, json.Unmarshal(msg.Result, dst)
}

func (p *server) newRequest(method string, params object) *request {
	call := &request{Version: "2.0", ID: p.seq.Add(1), Method: method, Params: params, timeout: p.timeout}
	if !p.stateless && method != "tools/call" {
		return call
	}
	call.Params = maps.Clone(params)
	if call.Params == nil {
		call.Params = object{}
	}
	meta := object{}
	if p.stateless {
		meta["io.modelcontextprotocol/protocolVersion"] = statelessVersion
		meta["io.modelcontextprotocol/clientInfo"] = clientInfo()
		meta["io.modelcontextprotocol/clientCapabilities"] = object{}
	}
	if method == "tools/call" {
		meta["progressToken"] = call.ID
	}
	call.Params["_meta"] = meta
	return call
}

func (p *server) request(ctx context.Context, method string, params object, dst any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// A stdio server has one scanner. Wait for its current reader without
	// touching the running request when a queued caller cancels.
	if p.remote == nil {
		select {
		case p.stdioSlot <- struct{}{}:
			defer func() { <-p.stdioSlot }()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	call := p.newRequest(method, params)
	if !p.stateless {
		return p.exchange(ctx, call, dst)
	}
	var raw json.RawMessage
	if err := p.exchange(ctx, call, &raw); err != nil {
		return err
	}
	var status struct{ ResultType string }
	if err := json.Unmarshal(raw, &status); err != nil {
		return err
	}
	if status.ResultType != "" && status.ResultType != "complete" {
		return fmt.Errorf("unsupported MCP %s result type %q", method, status.ResultType)
	}
	return json.Unmarshal(raw, dst)
}

func (p *server) exchange(ctx context.Context, call *request, dst any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if call.timeout > 0 {
		var cancel context.CancelCauseFunc
		ctx, cancel = context.WithCancelCause(ctx)
		defer cancel(nil)
		call.timer = time.AfterFunc(call.timeout, func() { cancel(context.DeadlineExceeded) })
		defer call.timer.Stop()
	}
	var err error
	if p.remote != nil {
		err = p.remote.send(ctx, call, dst)
	} else {
		err = p.sendStdio(ctx, call, dst)
	}
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return err
}
