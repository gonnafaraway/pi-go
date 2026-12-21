package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/usecase/metrics"
)

// ContentTools can return images and text together.
type ContentTools interface {
	ExecuteContent(context.Context, string, json.RawMessage) ([]agent.Block, error)
}

// ParallelTools explicitly opts side-effect-free operations into concurrent use.
type ParallelTools interface{ Parallel(string) bool }

func (c *Chat) invoke(ctx context.Context, b agent.Block) agent.Message {
	if t := metrics.From(ctx); t != nil {
		defer t.Tool(time.Now())
	}
	content, err := c.runner.Call(ctx, c.tools, b)
	if err != nil {
		content = agent.Text(err.Error())
	}
	return agent.Message{Role: "toolResult", ToolCallID: b.ID, ToolName: b.Name, Content: content, IsError: err != nil}
}

func (c *Chat) execute(
	ctx context.Context,
	blocks []agent.Block,
	truncated bool,
	emit func(agent.Event),
) ([]agent.Message, error) {
	var meta agent.ShellContext
	if log, ok := c.log.(interface{ SessionIdentity() (string, string) }); ok {
		meta.ID, meta.File = log.SessionIdentity()
	}
	if model, ok := c.model.(interface {
		ModelIdentity() (string, string, string)
	}); ok {
		meta.Provider, meta.Model, meta.Thinking = model.ModelIdentity()
	}
	ctx = agent.WithShellContext(ctx, meta)
	var calls []agent.Block
	policy, parallel := c.tools.(ParallelTools)
	for _, b := range blocks {
		if b.Type != "toolCall" {
			continue
		}
		calls = append(calls, b)
	}
	results := make([]agent.Message, len(calls))
	if parallel && len(calls) > 1 {
		// Observers, including JS hooks, expect a single event stream.
		var mu sync.Mutex
		send := emit
		emit = func(e agent.Event) {
			mu.Lock()
			defer mu.Unlock()
			send(e)
		}
	}
	run := func(b agent.Block) agent.Message {
		ctx := agent.WithProgress(ctx, func(update agent.ToolUpdate) {
			emit(
				agent.Event{
					Type:          "tool_execution_update",
					ToolCallID:    b.ID,
					ToolName:      b.Name,
					Args:          b.Arguments,
					PartialResult: &update,
				},
			)
		})
		return c.invoke(ctx, b)
	}
	start := func(b agent.Block) {
		emit(agent.Event{Type: "tool_execution_start", ToolCallID: b.ID, ToolName: b.Name, Args: b.Arguments})
	}
	finish := func(result agent.Message) error {
		emit(
			agent.Event{
				Type:       "tool_execution_end",
				ToolCallID: result.ToolCallID,
				ToolName:   result.ToolName,
				Result:     &result,
				IsError:    result.IsError,
			},
		)
		return c.record(result, emit)
	}
	if truncated {
		for i, b := range calls {
			start(b)
			results[i] = agent.Message{
				Role:       "toolResult",
				ToolCallID: b.ID,
				ToolName:   b.Name,
				IsError:    true,
				Content: agent.Text(
					fmt.Sprintf(
						"Tool call %q was skipped because the response reached the output token limit. Re-issue the tool call with complete arguments.",
						b.Name,
					),
				),
			}
			if err := finish(results[i]); err != nil {
				return nil, err
			}
		}
		return results, nil
	}
	// Writes and tools without an explicit read-only policy form barriers.
	for first := 0; first < len(calls); {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		end := first + 1
		if parallel && policy.Parallel(calls[first].Name) {
			for end < len(calls) && policy.Parallel(calls[end].Name) {
				end++
			}
		}
		if end == first+1 {
			start(calls[first])
			results[first] = run(calls[first])
		} else {
			var wg sync.WaitGroup
			slots := make(chan struct{}, 8)
			for i := first; i < end; i++ {
				start(calls[i])
				slots <- struct{}{}
				wg.Go(func() { defer func() { <-slots }(); results[i] = run(calls[i]) })
			}
			wg.Wait()
		}
		for _, m := range results[first:end] {
			if err := finish(m); err != nil {
				return nil, err
			}
		}
		first = end
	}
	return results, nil
}
