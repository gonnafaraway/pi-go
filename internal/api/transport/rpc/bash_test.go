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
	state := State{Log: log, Bash: func(ctx context.Context, command string) (tools.ShellResult, error) {
		<-ctx.Done()
		return tools.ShellResult{Cancelled: true, Output: command}, nil
	}}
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
		State{Bash: local.Bash},
	); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "bash disabled") {
		t.Fatal(out.String())
	}
}
