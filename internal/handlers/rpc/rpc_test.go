package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
	"github.com/gonnafaraway/pi-go/internal/usecase/chat"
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

func TestAbortBeforeOrDuringRequest(t *testing.T) {
	f := fixture{make(chan struct{})}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var out bytes.Buffer
	in := strings.NewReader(`{"type":"prompt","message":"wait"}
{"type":"abort"}
{"type":"get_state"}
`)
	if err := Serve(ctx, in, &out, chat.New(f, f, f, nil), State{}); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	var ends, settled int
	var state bool
	for dec.More() {
		var event object
		if err := dec.Decode(&event); err != nil {
			t.Fatal(err)
		}
		switch event["type"] {
		case "agent_end":
			ends++
			if _, ok := event["messages"].([]any); !ok {
				t.Fatal(event)
			}
		case "agent_settled":
			settled++
			if ends != 1 || event["aborted"] != true {
				t.Fatal(event)
			}
		case "response":
			if event["command"] == "get_state" {
				state = settled == 1 && event["data"].(object)["isStreaming"] == false
			}
		}
	}
	if !state || ends != 1 || settled != 1 {
		t.Fatal(out.String())
	}
}

func TestQueueDuringStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	f := fixture{make(chan struct{})}
	in, commands := io.Pipe()
	events, out := io.Pipe()
	defer func() { _ = commands.Close(); _ = events.Close() }()
	done := make(chan error, 1)
	log := new(session.Log)
	go func() { done <- Serve(ctx, in, out, chat.New(f, f, log, nil), State{Log: log}); _ = out.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = events.CloseWithError(ctx.Err()); _ = commands.Close() })
	defer stop()
	dec := json.NewDecoder(events)
	var queue []chat.Pending
	read := func(kind string) object {
		for {
			var e object
			if err := dec.Decode(&e); err != nil {
				t.Fatal(err)
			}
			if e["type"] == "queue_update" {
				var pending chat.Pending
				raw, err := json.Marshal(e)
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(raw, &pending); err != nil {
					t.Fatal(err)
				}
				queue = append(queue, pending)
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
	snapshot := command(`{"type":"get_entries"}`)
	leaf, ok := snapshot["leafId"].(string)
	if !ok || len(snapshot["entries"].([]any)) != 1 {
		t.Fatal(snapshot)
	}
	tree := command(`{"type":"get_tree"}`)
	if tree["leafId"] != leaf || len(tree["tree"].([]any)) != 1 {
		t.Fatal(tree)
	}
	after := command(fmt.Sprintf(`{"type":"get_entries","since":%q}`, leaf))
	if len(after["entries"].([]any)) != 0 {
		t.Fatal(after)
	}
	prompts := command(`{"type":"get_fork_messages"}`)
	if len(prompts["messages"].([]any)) != 1 {
		t.Fatal(prompts)
	}
	command(`{"type":"follow_up","message":"last"}`)
	command(`{"type":"prompt","message":"first","streamingBehavior":"steer"}`)
	if command(`{"type":"get_state"}`)["pendingMessageCount"] != float64(2) {
		t.Fatal("missing queue")
	}
	close(f.release)
	end := read("agent_end")
	if end["willRetry"] != false || read("agent_settled")["aborted"] != false {
		t.Fatal("unexpected completion", end)
	}
	want := []chat.Pending{
		{Steering: []string{}, FollowUp: []string{"last"}},
		{Steering: []string{"first"}, FollowUp: []string{"last"}},
		{Steering: []string{}, FollowUp: []string{"last"}},
		{Steering: []string{}, FollowUp: []string{}},
	}
	if !reflect.DeepEqual(queue, want) {
		t.Fatalf("queue events: %+v", queue)
	}
	b, _ := json.Marshal(end["messages"])
	if !strings.Contains(string(b), "first") || strings.Index(string(b), "last") < strings.Index(string(b), "first") {
		t.Fatal(string(b))
	}
	if command(`{"type":"get_last_assistant_text"}`)["text"] != "last" {
		t.Fatal("bad follow up")
	}
	command(`{"type":"prompt","message":"again"}`)
	read("agent_end")
	if e := read("agent_settled"); e["aborted"] != false {
		t.Fatal(e)
	}
	_ = commands.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
