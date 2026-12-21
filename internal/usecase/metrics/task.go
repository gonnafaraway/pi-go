// Package metrics collects task-level observations without retaining content.
package metrics

import (
	"context"
	"sync"
	"time"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
)

type Report struct {
	TaskID        string    `json:"taskId,omitempty"`
	Completed     bool      `json:"completed"`
	Verified      *bool     `json:"verified"`
	EndToEndMS    float64   `json:"e2eMs"`
	TTFT          *float64  `json:"ttftMs"`
	TPOT          *float64  `json:"tpotMs"`
	Throughput    *float64  `json:"tokensPerSecond"`
	Calls         int       `json:"llmCalls"`
	Input         *int      `json:"inputTokens"`
	Output        *int      `json:"outputTokens"`
	Cached        *int      `json:"cacheReadTokens"`
	CacheHit      *float64  `json:"cacheHitRate"`
	Cost          *float64  `json:"costUsd"`
	ToolLatency   []float64 `json:"toolLatencyMs"`
	ToolCalls     int       `json:"toolCalls"`
	ToolErrors    int       `json:"toolErrors"`
	Matched       int       `json:"matchedTools"`
	Compared      int       `json:"comparedTools"`
	Accuracy      *float64  `json:"toolCallAccuracy"`
	Recoveries    int       `json:"recoveries"`
	Interruptions int       `json:"interruptions"`
	RecoveryRate  *float64  `json:"recoveryRate"`
	PeakRSS       *uint64   `json:"processPeakRssBytes"`
}

type Task struct {
	mu                   sync.Mutex
	started              time.Time
	first                time.Time
	decode               time.Duration
	intervals            int
	expected             []string
	usage, priced        int
	input, output, cache int
	cost                 float64
	report               Report
}

type key struct{}

func Start(ctx context.Context, id string, expected []string) (context.Context, *Task) {
	t := &Task{started: time.Now(), expected: expected, report: Report{TaskID: id, ToolLatency: []float64{}}}
	return context.WithValue(ctx, key{}, t), t
}
func From(ctx context.Context) *Task { t, _ := ctx.Value(key{}).(*Task); return t }
func ms(d time.Duration) float64     { return float64(d) / float64(time.Millisecond) }
func ratio(n, d int) *float64 {
	if d <= 0 {
		return nil
	}
	return new(float64(n) / float64(d))
}

func (t *Task) Observe(e agent.Event) {
	t.mu.Lock()
	defer t.mu.Unlock()
	r := &t.report
	switch e.Type {
	case "message_start":
		if e.Message != nil && e.Message.Role == "assistant" {
			t.first = time.Time{}
			r.Calls++
		}
	case "message_update":
		if e.Delta != "" && t.first.IsZero() {
			t.first = time.Now()
			if r.TTFT == nil {
				r.TTFT = new(ms(t.first.Sub(t.started)))
			}
		}
	case "tool_execution_end":
		if e.IsError {
			r.ToolErrors++
		} else if r.ToolCalls < len(t.expected) && t.expected[r.ToolCalls] == e.ToolName {
			r.Matched++
		}
		r.ToolCalls++
	case "auto_retry_end":
		r.Interruptions++
		if e.Success != nil && *e.Success {
			r.Recoveries++
		}
	}
}

func (t *Task) Response(u *agent.Usage) {
	if u == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.usage++
	t.input += u.Input + u.CacheRead + u.CacheWrite
	t.cache += u.CacheRead
	t.output += u.Output
	if u.Cost != nil {
		t.priced++
		t.cost += u.Cost.Total
	}
	if !t.first.IsZero() && u.Output > 1 && u.Reasoning == 0 {
		t.decode += time.Since(t.first)
		t.intervals += u.Output - 1
	}
}

func (t *Task) Tool(start time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.report.ToolLatency = append(t.report.ToolLatency, ms(time.Since(start)))
}

func (t *Task) Recovery(ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.report.Interruptions++
	if ok {
		t.report.Recoveries++
	}
}

func (t *Task) Finish(completed bool, verified *bool, peak *uint64) Report {
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.report
	r.EndToEndMS = ms(time.Since(t.started))
	r.Completed = completed
	r.Verified = verified
	r.PeakRSS = peak
	if t.usage > 0 && t.usage == r.Calls {
		r.Input = new(t.input)
		r.Output = new(t.output)
		r.Cached = new(t.cache)
		r.CacheHit = ratio(t.cache, t.input)
		if t.priced == t.usage {
			r.Cost = new(t.cost)
		}
	}
	if t.intervals > 0 && t.decode > 0 {
		r.TPOT = new(ms(t.decode) / float64(t.intervals))
		r.Throughput = new(float64(t.intervals) / t.decode.Seconds())
	}
	if len(t.expected) > 0 {
		r.Compared = max(r.ToolCalls, len(t.expected))
		r.Accuracy = ratio(r.Matched, r.Compared)
	}
	r.RecoveryRate = ratio(r.Recoveries, r.Interruptions)
	return r
}
