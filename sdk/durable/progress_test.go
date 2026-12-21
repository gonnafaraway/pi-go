package durable_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
	"github.com/gonnafaraway/pi-go/sdk/durable"
	"github.com/gonnafaraway/pi-go/sdk/telemetry"
)

type liveFixture struct{ fixture }

func (f *liveFixture) Complete(
	ctx context.Context,
	msgs []pi.Message,
	defs []pi.Tool,
	delta func(string),
) (pi.Message, error) {
	delta("private-delta")
	return f.fixture.Complete(ctx, msgs, defs, delta)
}

func (f *liveFixture) Execute(ctx context.Context, _ string, _ json.RawMessage) (string, error) {
	pi.ReportToolProgress(ctx, "private-progress")
	if err := durable.SaveToolState(ctx, json.RawMessage(`"private-receipt"`)); err != nil {
		return "", err
	}
	return "result", nil
}

func TestLiveProgressAndReports(t *testing.T) {
	f := new(liveFixture)
	mem := new(telemetry.Memory)
	var updates []durable.Progress
	h := open(t, "", durable.Options{Tools: f, Model: f, Telemetry: mem, OnProgress: func(p durable.Progress) {
		updates = append(updates, p)
		if p.Update != nil {
			panic("private-listener-error")
		}
	}})
	sub, err := h.Root().Submit(durable.Input{Text: "run"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := sub.Wait(t.Context())
	if err != nil || res.Status != "done" {
		t.Fatal(res, err)
	}
	if len(updates) != 3 || updates[0].Delta != "private-delta" || updates[2].Delta != "private-delta" {
		t.Fatal(updates)
	}
	update := updates[1]
	if update.SubmissionID != sub.ID() || update.ConversationID != h.Root().ID() ||
		update.ToolCallID != "one" || update.ToolName != "write" || update.Update == nil ||
		update.Update.Content[0].Text != "private-progress" {
		t.Fatal(update)
	}
	measurements := mem.Measurements("pi.durable.reports")
	if len(measurements) != 1 || measurements[0].Attributes["type"] != "listener_error" || measurements[0].Value != 1 {
		t.Fatal(measurements)
	}
	var report, checkpoint bool
	for _, span := range mem.Spans() {
		if span.Attributes["task.name"] != "pi.tool" {
			continue
		}
		if span.Attributes["tool.name"] != "write" || span.Attributes["outcome"] != "done" {
			t.Fatal(span.Attributes)
		}
		for _, e := range span.Events {
			switch e.Name {
			case "pi.durable.report":
				report = e.Attributes["type"] == "listener_error"
			case "pi.durable.checkpoint":
				checkpoint = e.Attributes["phase"] == "tool"
			}
		}
	}
	if !report || !checkpoint {
		t.Fatal(mem.Spans())
	}
	v, err := h.Root().View()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal([]any{v, mem.Spans(), mem.Measurements("")})
	if err != nil || strings.Contains(string(raw), "private-") {
		t.Fatal("transient output reached journal or telemetry", err)
	}
}

func TestTaskPhaseReport(t *testing.T) {
	mem := new(telemetry.Memory)
	def := durable.TaskDefinition{
		Name:    "collect",
		Version: 1,
		Initial: "lookup",
		Phases: map[string]durable.TaskHandler{
			"lookup": func(context.Context, durable.TaskState) (durable.TaskStep, error) {
				return durable.TaskStep{}, errors.New("private-failure")
			},
		},
	}
	h := open(t, "", durable.Options{Tasks: []durable.TaskDefinition{def}, Telemetry: mem})
	sub, err := h.Root().Submit(durable.Input{Task: &durable.TaskInput{Kind: def.Name}})
	if err != nil {
		t.Fatal(err)
	}
	if r, err := sub.Wait(t.Context()); err != nil || r.Status != "unanswered" {
		t.Fatal(r, err)
	}
	durations := mem.Measurements("pi.durable.phase.duration")
	if len(durations) != 1 || durations[0].Attributes["phase"] != "lookup" ||
		durations[0].Attributes["outcome"] != "faulted" {
		t.Fatal(durations)
	}
	data, err := json.Marshal(mem.Spans())
	if err != nil || strings.Contains(string(data), "private-") || len(mem.Measurements("pi.durable.reports")) != 1 {
		t.Fatal(string(data), err)
	}
}
