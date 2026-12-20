package rpc

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type compactModel struct{ release chan struct{} }

func (m compactModel) Complete(
	ctx context.Context,
	msgs []agent.Message,
	_ []agent.Tool,
	_ func(string),
) (agent.Message, error) {
	select {
	case <-ctx.Done():
		return agent.Message{}, ctx.Err()
	case <-m.release:
		return agent.Message{Role: "assistant", Content: agent.Text("summary text")}, nil
	}
}

func TestRPCManualCompaction(t *testing.T) {
	for _, abort := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		log := new(session.Log)
		for _, text := range []string{"old context", "retained text"} {
			if err := log.Append(agent.Message{Role: "user", Content: agent.Text(text)}); err != nil {
				t.Fatal(err)
			}
		}
		model := compactModel{make(chan struct{})}
		c := chat.New(model, nil, log, log.History())
		c.ConfigureCompaction(1000, 100, 4, true)
		in, commands := io.Pipe()
		events, out := io.Pipe()
		done := make(chan error, 1)
		go func() { done <- Serve(ctx, in, out, c, State{Log: log}); _ = out.Close() }()
		stop := context.AfterFunc(ctx, func() { _ = events.CloseWithError(ctx.Err()); _ = commands.Close() })
		dec := json.NewDecoder(events)
		receive := func(kind string) object {
			t.Helper()
			var e object
			if err := dec.Decode(&e); err != nil || e["type"] != kind {
				t.Fatal(kind, e, err)
			}
			return e
		}
		send := func(command string) {
			t.Helper()
			if err := json.NewEncoder(commands).Encode(object{"id": command, "type": command}); err != nil {
				t.Fatal(err)
			}
		}
		send("compact")
		if receive("compaction_start")["reason"] != "manual" {
			t.Fatal("missing reason")
		}
		send("get_state")
		state := receive("response")["data"].(object)
		if state["isCompacting"] != true || state["isStreaming"] != false {
			t.Fatal(state)
		}
		if abort {
			send("abort")
			if receive("response")["command"] != "abort" {
				t.Fatal("abort not acknowledged")
			}
		} else {
			close(model.release)
		}
		end := receive("compaction_end")
		if end["aborted"] != abort || end["willRetry"] != false || end["reason"] != "manual" {
			t.Fatal(end)
		}
		resp := receive("response")
		if resp["id"] != "compact" || resp["success"] == abort {
			t.Fatal(resp)
		}
		if abort {
			if end["result"] != nil || end["errorMessage"] != nil || session.Text(log.History()[0]) != "old context" {
				t.Fatal(end)
			}
		} else {
			entries, err := log.Entries("")
			if err != nil || len(entries) == 0 || entries[len(entries)-1].Type != "compaction" {
				t.Fatal("missing compaction in journal", err)
			}
			result := end["result"].(object)
			data, _ := json.Marshal(end)
			if result["summary"] != "summary text" || result["firstKeptEntryId"] == "" ||
				strings.Contains(string(data), "retained text") {
				t.Fatal(end)
			}
		}
		_ = commands.Close()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		stop()
		cancel()
		_ = events.Close()
	}
}
