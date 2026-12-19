// Package rpc serves newline-delimited Pi commands. Only one turn runs at once.
package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type State struct{ ID, Path, Provider, Model string }
type request struct{ ID, Type, Message string }
type object = map[string]any

func Serve(ctx context.Context, in io.Reader, out io.Writer, c *chat.Chat, state State) error {
	var mu sync.Mutex
	enc := json.NewEncoder(out)
	var writeErr error
	send := func(v any) {
		mu.Lock()
		defer mu.Unlock()
		if writeErr == nil {
			writeErr = enc.Encode(v)
		}
	}
	var active context.CancelFunc
	var done chan struct{}
	scan := bufio.NewScanner(in)
	scan.Buffer(nil, 16<<20)
	for scan.Scan() {
		select {
		case <-done:
			active = nil
		default:
		}
		var req request
		err := json.Unmarshal(scan.Bytes(), &req)
		resp := object{"type": "response", "command": req.Type, "success": true}
		if req.ID != "" {
			resp["id"] = req.ID
		}
		if err == nil {
			switch req.Type {
			case "get_state":
				resp["data"] = object{"isStreaming": active != nil, "sessionId": state.ID, "sessionFile": state.Path, "model": object{"id": state.Model, "provider": state.Provider}}
			case "get_messages", "get_last_assistant_text":
				if active != nil {
					err = errors.New("agent busy")
					break
				}
				history := c.History()
				if req.Type == "get_messages" {
					resp["data"] = object{"messages": history}
					break
				}
				var text string
				for i := len(history) - 1; i >= 0; i-- {
					if history[i].Role == "assistant" {
						for _, b := range history[i].Content {
							text += b.Text
						}
						break
					}
				}
				resp["data"] = object{"text": text}
			case "abort":
				if active != nil {
					active()
				}
			case "prompt":
				if active != nil || req.Message == "" {
					err = errors.New("agent busy or empty prompt")
					break
				}
				run, cancel := context.WithCancel(ctx)
				active = cancel
				done = make(chan struct{})
				send(resp)
				go func(finished chan struct{}, prompt string) {
					defer close(finished)
					defer cancel()
					err := c.Prompt(run, prompt, func(e agent.Event) { send(e) })
					if err != nil {
						send(object{"type": "error", "error": err.Error()})
					}
				}(done, req.Message)
				continue
			default:
				err = errors.New("unsupported command")
			}
		}
		if err != nil {
			resp["success"] = false
			resp["error"] = err.Error()
		}
		send(resp)
	}
	if active != nil {
		<-done
	}
	return errors.Join(scan.Err(), writeErr)
}
