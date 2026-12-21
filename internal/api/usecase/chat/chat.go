// Package chat orchestrates a single conversation. A conversation has one writer.
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type Model interface {
	Complete(context.Context, []agent.Message, []agent.Tool, func(string)) (agent.Message, error)
}
type Tools interface {
	Definitions() []agent.Tool
	Execute(context.Context, string, json.RawMessage) (string, error)
}
type Journal interface{ Append(agent.Message) error }

type Chat struct {
	blockImages               bool
	sessionHandler            SessionHandler
	initialSystem             func() agent.PromptSections
	usageStart                int
	awaitingUsage             bool
	maxTurns                  int
	runner                    ToolRunner
	tokenLimits               func() (int, int)
	reload                    func(context.Context) error
	observe                   func(context.Context, agent.Event) []string
	reserveTokens, keepTokens int
	dynamicWindow             bool
	source                    string
	contextWindow             int
	autoCompact               bool
	expand                    func(string) string
	model                     Model
	tools                     Tools
	log                       Journal
	history                   []agent.Message
}

func New(model Model, tools Tools, log Journal, history []agent.Message) *Chat {
	c := &Chat{model: model, tools: tools}
	c.Switch(log, history)
	return c
}

func (c *Chat) SetObserver(observe func(context.Context, agent.Event) []string) { c.observe = observe }

// SetTools binds new tools between calls without changing the model session
// or resetting the conversation's token counters.
func (c *Chat) SetTools(tools Tools) {
	c.tools = tools
	c.bindJournal()
}

func (c *Chat) bindJournal() {
	if aware, ok := c.model.(interface{ SetJournal(Journal) }); ok {
		aware.SetJournal(c.log)
	}
	if aware, ok := c.tools.(interface{ SetJournal(Journal) }); ok {
		aware.SetJournal(c.log)
	}
}
func (c *Chat) SetReload(fn func(context.Context) error) { c.reload = fn }
func (c *Chat) Reload(ctx context.Context) error {
	if c.reload == nil {
		return nil
	}
	return c.reload(ctx)
}

func (c *Chat) SetSource(source string) { c.source = source }

func (c *Chat) SetExpander(expand func(string) string) { c.expand = expand }

// ToolDefinitions returns the tools visible to the current session.
func (c *Chat) ToolDefinitions() []agent.Tool {
	if c.tools == nil {
		return nil
	}
	return c.tools.Definitions()
}

func (c *Chat) History() []agent.Message { return append([]agent.Message(nil), c.history...) }

func (c *Chat) record(m agent.Message, emit func(agent.Event)) error {
	m.Timestamp = time.Now().UnixMilli()
	if err := c.log.Append(m); err != nil {
		return fmt.Errorf("save message: %w", err)
	}
	c.history = append(c.history, m)
	if m.Role != "assistant" {
		emit(agent.Event{Type: "message_start", Message: &m})
	}
	emit(agent.Event{Type: "message_end", Message: &m})
	return nil
}

func (c *Chat) Prompt(ctx context.Context, prompt string, emit func(agent.Event)) error {
	return c.PromptQueued(ctx, prompt, emit, new(Queue).Next)
}

// PromptQueued polls for steering between turns and follow-ups at idle boundaries.
func (c *Chat) PromptQueued(
	ctx context.Context,
	prompt string,
	emit func(agent.Event),
	next func(bool) []string,
) error {
	return c.PromptWithImages(ctx, prompt, nil, emit, next)
}

// PromptWithImages attaches image blocks to the initial user input only.
func (c *Chat) PromptWithImages(
	ctx context.Context,
	prompt string,
	images []agent.Block,
	emit func(agent.Event),
	next func(bool) []string,
) error {
	if next == nil {
		next = new(Queue).Next
	}
	return c.RunInput(ctx, Input{Text: prompt, Images: images}, emit, func(idle bool) []Input {
		var batch []Input
		for _, text := range next(idle) {
			batch = append(batch, Input{Text: text})
		}
		return batch
	})
}

// RunInput preserves images alongside each steering and follow-up message.
func (c *Chat) RunInput(ctx context.Context, prompt Input, emit func(agent.Event), next func(bool) []Input) error {
	if prompt.Text == "" {
		return errors.New("empty prompt")
	}
	return c.loop(ctx, []Input{prompt}, emit, next)
}

// SetTurnLimit sets an optional per-run budget. Zero removes the limit.
func (c *Chat) SetTurnLimit(limit int) error {
	if limit < 0 {
		return errors.New("turn limit cannot be negative")
	}
	c.maxTurns = limit
	return nil
}

// Continue retries an interrupted model turn without duplicating any input or tool call.
func (c *Chat) Continue(ctx context.Context, emit func(agent.Event), next func(bool) []Input) error {
	history := modelHistory(c.history)
	if len(history) == 0 {
		return errors.New("cannot continue an empty conversation")
	}
	role := history[len(history)-1].Role
	if role != "user" && role != "toolResult" {
		return fmt.Errorf("cannot continue from message role %q", role)
	}
	return c.loop(ctx, nil, emit, next)
}

func (c *Chat) loop(ctx context.Context, pending []Input, emit func(agent.Event), next func(bool) []Input) error {
	if next == nil {
		next = new(Queue).NextInputs
	}
	if emit == nil {
		emit = func(agent.Event) {}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var emitted []agent.Message
	send := emit
	emit = func(e agent.Event) {
		if e.Type == "message_end" && e.Message != nil {
			emitted = append(emitted, *e.Message)
		}
		send(e)
		if c.observe != nil {
			for _, note := range c.observe(ctx, e) {
				send(agent.Event{Type: "extension_notify", Delta: note})
			}
		}
	}
	emit(agent.Event{Type: "agent_start"})
	defer func() {
		emit(agent.Event{Type: "agent_end", Messages: emitted})
		emit(agent.Event{Type: "agent_settled", Aborted: ctx.Err() != nil})
	}()
	pending = append(pending, next(false)...)
	for turn := 0; ; turn++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		emit(agent.Event{Type: "turn_start"})
		handled := 0
		for _, input := range pending {
			text := input.Text
			if hooks, ok := c.tools.(interface {
				Input(context.Context, string, string) (string, bool, []string, error)
			}); ok {
				source := c.source
				if source == "" {
					source = "interactive"
				}
				transformed, skip, notes, err := hooks.Input(ctx, text, source)
				if err != nil {
					return err
				}
				for _, note := range notes {
					emit(agent.Event{Type: "extension_notify", Delta: note})
				}
				if skip {
					handled++
					continue
				}
				text = transformed
			}
			if c.expand != nil {
				text = c.expand(text)
			}
			if text == "" {
				return errors.New("empty prompt")
			}
			if err := c.recordInitialSystem(emit); err != nil {
				return err
			}
			content := append(agent.Text(text), input.Images...)
			if err := c.record(agent.Message{Role: "user", Content: content}, emit); err != nil {
				return err
			}
		}
		if handled > 0 && handled == len(pending) && turn == 0 {
			return nil
		}
		if err := c.compactIfNeeded(ctx, emit); err != nil {
			return err
		}
		m, err := c.completeTurn(ctx, emit)
		if errors.Is(ctx.Err(), context.Canceled) {
			return c.recordAborted(m, emit)
		}
		if err != nil {
			return fmt.Errorf("complete turn: %w", err)
		}
		truncated := m.StopReason == "length"
		if len(m.Content) == 0 && truncated {
			return errors.New("model reached its output token limit without returning content")
		}
		if len(m.Content) == 0 {
			return errors.New("empty model reply")
		}
		m.Role = "assistant"
		if !truncated {
			m.StopReason = "stop"
			for _, b := range m.Content {
				if b.Type == "toolCall" {
					m.StopReason = "toolUse"
				}
			}
		}
		if err := c.record(m, emit); err != nil {
			return err
		}
		results, err := c.execute(ctx, m.Content, truncated, emit)
		if err != nil {
			return err
		}
		emit(agent.Event{Type: "turn_end", Message: &m, ToolResults: results})
		if err := ctx.Err(); err != nil {
			return err
		}
		if truncated && len(results) == 0 {
			return errors.New("model response was truncated at the output token limit")
		}
		if c.autoCompact && usageTokens(m) > c.window() {
			if err := c.autoCompactHistory(ctx, "overflow", false, emit); err != nil && !errors.Is(err, errTooShort) {
				return err
			}
		}
		if c.maxTurns > 0 && turn+1 >= c.maxTurns {
			if m.StopReason == "stop" {
				return nil
			}
			return fmt.Errorf("turn limit reached (%d)", c.maxTurns)
		}
		pending = next(m.StopReason == "stop")
		if len(pending) == 0 && m.StopReason == "stop" {
			return nil
		}
	}
}

// Switch replaces history and its journal while the conversation is idle.
func (c *Chat) Switch(log Journal, history []agent.Message) {
	c.log = log
	c.history = history
	if model, ok := c.model.(interface{ SetSessionID(string) }); ok {
		if session, ok := log.(interface{ SessionID() string }); ok {
			model.SetSessionID(session.SessionID())
		}
	}
	c.resetUsage()
	c.bindJournal()
}
