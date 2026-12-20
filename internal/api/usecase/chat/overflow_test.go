package chat_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type overflowing struct {
	sequence
	repeat bool
}

func (m *overflowing) Complete(
	_ context.Context,
	h []agent.Message,
	tools []agent.Tool,
	_ func(string),
) (agent.Message, error) {
	if len(tools) == 0 {
		m.summaries++
		return agent.Message{Content: agent.Text("previous work")}, nil
	}
	m.calls++
	if m.calls == 1 || m.repeat {
		return agent.Message{}, errors.New("openai: 413 Request Entity Too Large")
	}
	if len(h) != 2 || !strings.Contains(session.Text(h[0]), "previous work") || session.Text(h[1]) != "recent input" {
		return agent.Message{}, errors.New("bad history")
	}
	return agent.Message{Content: agent.Text("success")}, nil
}

func TestOverflowRecovery(t *testing.T) {
	for _, repeat := range []bool{false, true} {
		log, _, err := session.Open(t.TempDir(), "", false, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range []agent.Message{{Role: "user", Content: agent.Text("old")}, {Role: "assistant", Content: agent.Text("done")}} {
			if err = log.Append(m); err != nil {
				t.Fatal(err)
			}
		}
		model := &overflowing{repeat: repeat}
		c := chat.New(model, model, log, log.History())
		c.ConfigureCompaction(100000, 16384, 3, true)
		var retries int
		err = c.Prompt(t.Context(), "recent input", func(e agent.Event) {
			if e.Type == "compaction_end" && e.Reason == "overflow" && e.WillRetry {
				if e.Compaction == nil || e.Compaction.Summary == "" || len(e.Compaction.Kept) != 1 {
					t.Fatal("missing compaction payload", e)
				}
				retries++
			}
		})
		if (err != nil) != repeat || model.calls != 2 || model.summaries != 1 || retries != 1 {
			t.Fatal(err, model.calls, model.summaries, retries)
		}
		restored, err := session.Load(log.Path)
		if err != nil {
			t.Fatal(err)
		}
		if got := restored.History(); len(got) != len(c.History()) || session.Text(got[1]) != "recent input" {
			t.Fatal(got)
		}
	}
}

func TestOverflowDetection(t *testing.T) {
	for _, s := range []string{"prompt is too long: 4000 tokens", "request_too_large", "context_length_exceeded", "Input token count exceeds the maximum", "413: request", "input length exceeds model's maximum context length (2000)"} {
		if !chat.IsContextOverflow(errors.New(s)) {
			t.Error(s)
		}
	}
	for _, s := range []string{"Throttling error: too many tokens", "429 Too Many Requests", "rate limit: too many tokens", "other_request_too_large_error", "400: upstream status 413", "permission denied"} {
		if chat.IsContextOverflow(errors.New(s)) {
			t.Error(s)
		}
	}
}
