package metrics

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
)

func TestTaskAndSummary(t *testing.T) {
	ctx, task := Start(t.Context(), "test", []string{"read", "edit"})
	if From(ctx) != task {
		t.Fatal("missing observer")
	}
	task.Observe(agent.Event{Type: "message_start", Message: &agent.Message{Role: "assistant"}})
	task.Observe(agent.Event{Type: "message_update", Delta: "private prompt"})
	task.first = time.Now().Add(-time.Second)
	task.Response(&agent.Usage{Input: 6, CacheRead: 4, Output: 11, Cost: &agent.Cost{Total: 1}})
	task.Tool(time.Now())
	task.Observe(agent.Event{Type: "tool_execution_end", ToolName: "read"})
	task.Observe(agent.Event{Type: "tool_execution_end", ToolName: "edit", IsError: true})
	task.Recovery(true)
	r := task.Finish(true, new(true), new(uint64(123)))
	if r.TTFT == nil || *r.TPOT < 100 || *r.Throughput > 10 || *r.CacheHit != 0.4 || *r.Accuracy != 0.5 ||
		*r.RecoveryRate != 1 ||
		*r.Input != 10 ||
		*r.Output != 11 ||
		r.Calls != 1 ||
		len(r.ToolLatency) != 1 {
		t.Fatal(r)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for i := range 4 {
		r.Verified = new(i < 3)
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Contains(buf.String(), "private prompt") {
		t.Fatal("content leaked")
	}
	s, err := Summarize(&buf, 2)
	if err != nil || s.Groups != 1 || *s.PassK != .5 || *s.SuccessRate != .75 ||
		math.Abs(*s.CostPerSuccess-4.0/3) > 1e-8 {
		t.Fatal(s, err)
	}
}

func TestMissingEvidenceRemainsUnknown(t *testing.T) {
	_, task := Start(t.Context(), "", nil)
	r := task.Finish(true, nil, nil)
	if r.Input != nil || r.Verified != nil || r.Cost != nil || r.Accuracy != nil || r.RecoveryRate != nil {
		t.Fatal(r)
	}
	s, err := Summarize(strings.NewReader(`{"completed":true}`), 2)
	if err != nil || s.SuccessRate != nil || s.PassK != nil || s.CostPerSuccess != nil {
		t.Fatal(s, err)
	}
	if _, err := Summarize(strings.NewReader("{"), 1); err == nil {
		t.Fatal("malformed input")
	}
}
