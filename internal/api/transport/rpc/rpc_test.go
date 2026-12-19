package rpc

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type fixture struct{ release chan struct{} }

func (f fixture) Append(agent.Message) error                                       { return nil }
func (f fixture) Definitions() []agent.Tool                                        { return nil }
func (f fixture) Execute(context.Context, string, json.RawMessage) (string, error) { return "", nil }

func (f fixture) Complete(
	ctx context.Context,
	h []agent.Message,
	_ []agent.Tool,
	delta func(string),
) (agent.Message, error) {
	select {
	case <-ctx.Done():
		return agent.Message{}, ctx.Err()
	case <-f.release:
	}
	text := h[len(h)-1].Content[0].Text
	delta(text)
	return agent.Message{Content: agent.Text(text)}, nil
}

func TestQueueDuringStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	f := fixture{make(chan struct{})}
	in, commands := io.Pipe()
	events, out := io.Pipe()
	defer func() { _ = commands.Close(); _ = events.Close() }()
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, in, out, chat.New(f, f, f, nil), State{}); _ = out.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = events.CloseWithError(ctx.Err()); _ = commands.Close() })
	defer stop()
	dec := json.NewDecoder(events)
	read := func(kind string) object {
		for {
			var e object
			if err := dec.Decode(&e); err != nil {
				t.Fatal(err)
			}
			if e["type"] == kind {
				return e
			}
		}
	}
	command := func(line string) object {
		if _, err := io.WriteString(commands, line+"\n"); err != nil {
			t.Fatal(err)
		}
		r := read("response")
		if r["success"] != true {
			t.Fatal(r)
		}
		data, _ := r["data"].(map[string]any)
		return data
	}
	if command(`{"type":"prompt","message":"start"}`)["disposition"] != "started" {
		t.Fatal("not started")
	}
	read("message_end")
	command(`{"type":"follow_up","message":"last"}`)
	command(`{"type":"prompt","message":"first","streamingBehavior":"steer"}`)
	if command(`{"type":"get_state"}`)["pendingMessageCount"] != float64(2) {
		t.Fatal("missing queue")
	}
	close(f.release)
	end := read("agent_end")
	b, _ := json.Marshal(end["messages"])
	if !strings.Contains(string(b), "first") || strings.Index(string(b), "last") < strings.Index(string(b), "first") {
		t.Fatal(string(b))
	}
	if command(`{"type":"get_last_assistant_text"}`)["text"] != "last" {
		t.Fatal("bad follow up")
	}
	command(`{"type":"prompt","message":"again"}`)
	read("agent_end")
	_ = commands.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
