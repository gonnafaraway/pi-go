package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// ContentTools can return images and text together.
type ContentTools interface {
	ExecuteContent(context.Context, string, json.RawMessage) ([]agent.Block, error)
}

// ParallelTools explicitly opts side-effect-free operations into concurrent use.
type ParallelTools interface{ Parallel(string) bool }

func (c *Chat) invoke(ctx context.Context, b agent.Block) agent.Message {
	var content []agent.Block
	err := ctx.Err()
	if err == nil {
		b, err = c.validators.Validate(c.tools.Definitions(), b)
	}
	if err == nil {
		if handler, ok := c.tools.(interface {
			ExecuteCall(context.Context, agent.Block) ([]agent.Block, error)
		}); ok {
			content, err = handler.ExecuteCall(ctx, b)
		} else if multi, ok := c.tools.(ContentTools); ok {
			content, err = multi.ExecuteContent(ctx, b.Name, b.Arguments)
		} else {
			var text string
			text, err = c.tools.Execute(ctx, b.Name, b.Arguments)
			content = agent.Text(text)
		}
	}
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
		parallel = parallel && policy.Parallel(b.Name)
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
	if !parallel || len(calls) < 2 {
		for i, b := range calls {
			start(b)
			results[i] = run(b)
			if err := finish(results[i]); err != nil {
				return nil, err
			}
		}
		return results, nil
	}
	// Keep output and persistence deterministic regardless of completion order.
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i, b := range calls {
		start(b)
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			results[i] = run(b)
		})
	}
	wg.Wait()
	for _, m := range results {
		if err := finish(m); err != nil {
			return nil, err
		}
	}
	return results, nil
}
