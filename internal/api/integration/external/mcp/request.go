package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"sync"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// A progress token belongs to one tool call. Timers never outlive their call
// or supersede a caller's earlier deadline.
type request struct {
	handlers     *sync.WaitGroup
	fail         context.CancelCauseFunc
	subscription *listSubscription
	Version      string `json:"jsonrpc"`
	ID           int64  `json:"id,omitempty"`
	Method       string `json:"method"`
	Params       object `json:"params,omitempty"`
	peer         *server
	server       string
	timer        *time.Timer
	timeout      time.Duration
}

type response struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
	Result json.RawMessage
	Error  *struct {
		Message string
		Code    int
	}
}

func matchesID(raw json.RawMessage, id int64) bool {
	want := strconv.FormatInt(id, 10)
	return string(raw) == want || string(raw) == `"`+want+`"`
}

func (call *request) progress(ctx context.Context, params json.RawMessage) {
	var update struct {
		ProgressToken   json.RawMessage
		Progress, Total *float64
		Message         *string
	}
	if json.Unmarshal(params, &update) != nil || update.Progress == nil || !matchesID(update.ProgressToken, call.ID) {
		return
	}
	if call.timer != nil {
		call.timer.Reset(call.timeout)
	}
	text := ""
	if update.Message != nil {
		text = *update.Message
	} else {
		text = fmt.Sprintf("Progress %v", *update.Progress)
		if update.Total != nil {
			text += fmt.Sprintf("/%v", *update.Total)
		}
	}
	tool, _ := call.Params["name"].(string)
	agent.ReportProgress(ctx, text, map[string]any{"server": call.server, "tool": tool})
}

func (call *request) accept(ctx context.Context, msg response, dst any) (bool, error) {
	if call.subscription != nil {
		return call.subscription.receive(msg)
	}
	if msg.Method != "" {
		if msg.ID == nil && call.peer != nil && !call.peer.stateless {
			if msg.Method == "notifications/cancelled" {
				call.peer.incoming.cancel(msg.Params)
				return false, nil
			}
			call.peer.notify(changeFor(msg.Method))
		}
		if msg.ID != nil && call.peer != nil && call.peer.remote != nil && !call.peer.stateless {
			if call.handlers != nil && call.peer.callbacks.requests[msg.Method] != nil {
				return false, call.peer.startIncoming(ctx, msg, call.handlers, call.fail)
			}
			return false, call.peer.postAnswer(ctx, call.peer.answer(ctx, msg))
		}
		if msg.ID == nil && msg.Method == "notifications/progress" && call.Method == "tools/call" {
			call.progress(ctx, msg.Params)
		}
		return false, nil
	}
	if !matchesID(msg.ID, call.ID) {
		return false, nil
	}
	if msg.Error != nil {
		return false, &rejection{method: call.Method, message: msg.Error.Message, code: msg.Error.Code}
	}
	return true, json.Unmarshal(msg.Result, dst)
}

func (p *server) newRequest(method string, params object) *request {
	call := &request{
		peer:    p,
		server:  p.name,
		Version: "2.0",
		ID:      p.seq.Add(1),
		Method:  method,
		Params:  params,
		timeout: p.timeout,
	}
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
		meta["io.modelcontextprotocol/clientCapabilities"] = p.capabilities()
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
	if !p.stateless {
		return p.exchange(ctx, p.newRequest(method, params), dst)
	}
	return p.rounds(ctx, method, params, dst)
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
		if !p.stateless && len(p.callbacks.requests) > 0 {
			ctx, call.fail = context.WithCancelCause(ctx)
			call.handlers = new(sync.WaitGroup)
			defer call.handlers.Wait()
			defer call.fail(nil)
		}
		err = p.remote.send(ctx, call, dst)
	} else {
		err = p.sendStdio(ctx, call, dst)
	}
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return err
}
