package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestAbortBash(t *testing.T) {
	log, _, err := session.Open("", "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	c := chat.New(nil, nil, log, nil)
	state := State{
		Log: log,
		Bash: func(ctx context.Context, command string, _ func(string)) (tools.ShellResult, error) {
			<-ctx.Done()
			return tools.ShellResult{Cancelled: true, Output: command}, nil
		},
	}
	in := strings.NewReader(`{"type":"bash","id":"a","command":"example","excludeFromContext":true}
{"type":"abort_bash","id":"b"}
{"type":"get_messages","id":"c"}
`)
	var out bytes.Buffer
	if err := Serve(t.Context(), in, &out, c, state); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	for _, id := range []string{"b", "a", "c"} {
		var r struct {
			ID      string
			Success bool
			Data    struct {
				Cancelled bool
				Messages  []any
			}
		}
		if err := dec.Decode(
			&r,
		); err != nil || r.ID != id || !r.Success || id == "a" && !r.Data.Cancelled ||
			len(r.Data.Messages) != 0 {
			t.Fatal(r, err)
		}
	}
}

func TestBashStreamAndExcludedHistory(t *testing.T) {
	log, _, err := session.Open("", "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	state := State{Log: log, Bash: func(_ context.Context, _ string, emit func(string)) (tools.ShellResult, error) {
		emit("hello ")
		emit("мир")
		return tools.ShellResult{Output: "hello мир"}, nil
	}}
	in := strings.NewReader(`{"type":"bash","id":"a","command":"test","excludeFromContext":true}`)
	var out bytes.Buffer
	if err := Serve(t.Context(), in, &out, chat.New(nil, nil, log, nil), state); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	for _, want := range []string{"hello ", "мир"} {
		var event object
		if err := dec.Decode(
			&event,
		); err != nil || event["type"] != "bash_execution_update" || event["id"] != "a" ||
			event["delta"] != want {
			t.Fatal(event, err)
		}
	}
	entries, err := log.Entries("")
	if err != nil || len(entries) != 1 || !entries[0].Message.ExcludeFromContext || len(log.History()) != 0 {
		t.Fatal("excluded output did not stay in journal", err)
	}
}

func TestBashDisabled(t *testing.T) {
	local, err := tools.New("read", "")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Serve(
		t.Context(),
		strings.NewReader(`{"type":"bash","command":"echo forbidden"}`),
		&out,
		chat.New(nil, local, nil, nil),
		State{Bash: local.StreamBash},
	); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "bash disabled") {
		t.Fatal(out.String())
	}
}
