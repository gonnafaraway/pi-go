package chat

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/usecase/metrics"
)

var (
	overflow = regexp.MustCompile(
		`(?i)^(?:[\w .-]+: )?413(?:\s|:|$)|^[\w -]+ API error \(413\):|^400\s*(?:status code)?\s*\(no body\)|prompt (?:is )?too long|prompt exceeds max length|\brequest_too_large\b|decoded body exceeds \d+ bytes|input is too long for requested model|exceeds the context window|exceeds (?:the )?(?:model'?s )?maximum context length|context window exceeded|input token count.*exceeds the maximum|maximum prompt length is \d+|reduce the length of the messages|maximum context length is \d+ tokens|exceeds (?:the )?maximum allowed input length|input \(\d+ tokens\) is longer than the model'?s context length|exceeds the limit of \d+|exceeds the available context size|greater than the context length|context window exceeds limit|exceeded model token limit|too large for model with \d+ maximum context length|prompt has [\d,]+ tokens?, but the configured context size|model_context_window_exceeded|range of input length should be|context[_ ]length[_ ]exceeded|too many tokens|token limit exceeded`,
	)
	rateLimit = regexp.MustCompile(
		`(?i)^(?:throttling error|service unavailable):|rate limit|too many requests|^(?:[\w .-]+: )?429\b`,
	)
)

func IsContextOverflow(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	text := err.Error()
	return !rateLimit.MatchString(text) && overflow.MatchString(text)
}

func (c *Chat) window() int {
	if source, ok := c.model.(interface{ ContextSize() int }); ok && c.dynamicWindow {
		if n := source.ContextSize(); n > 0 {
			return n
		}
	}
	return c.contextWindow
}

func (c *Chat) autoCompactHistory(ctx context.Context, reason string, retry bool, emit func(agent.Event)) error {
	emit(agent.Event{Type: "compaction_start", Reason: reason})
	result, err := c.Compact(ctx, "")
	emit(compactionEnd(result, reason, retry, err))
	return err
}

func (c *Chat) earlyLength(m agent.Message) bool {
	if m.StopReason != "length" {
		return false
	}
	source, ok := c.model.(interface{ MaxOutputTokens() int })
	if !ok {
		return false
	}
	if identity, ok := c.model.(interface {
		ModelIdentity() (string, string, string)
	}); ok {
		provider, id, _ := identity.ModelIdentity()
		if m.Model != "" && m.Model != id || m.Provider != "" && m.Provider != provider {
			return false
		}
	}
	limit := source.MaxOutputTokens()
	return limit > 0 && (m.Usage == nil || m.Usage.Output < limit)
}

func (c *Chat) saveAttempt(m agent.Message) error {
	if journal, ok := c.log.(interface{ SaveUsage(*agent.Usage) error }); ok && m.Usage != nil {
		return journal.SaveUsage(m.Usage)
	}
	return nil
}

func (c *Chat) completeTurn(ctx context.Context, emit func(agent.Event)) (agent.Message, error) {
	if model, ok := c.model.(interface{ BeginTurn() }); ok {
		model.BeginTurn()
	}
	request := func() (answer agent.Message, failure error) {
		if t := metrics.From(ctx); t != nil {
			defer func() { t.Response(answer.Usage) }()
		}
		history := c.requestHistory()
		partial := agent.Message{Role: "assistant", Content: []agent.Block{}, Timestamp: time.Now().UnixMilli()}
		emit(agent.Event{Type: "message_start", Message: &partial})
		if stream, ok := c.model.(interface {
			Stream(context.Context, []agent.Message, []agent.Tool, func(agent.Update)) (agent.Message, error)
		}); ok {
			return stream.Stream(ctx, history, c.tools.Definitions(), func(update agent.Update) {
				event := agent.Event{Type: "message_update", AssistantMessageEvent: &update, Message: update.Partial}
				if update.Type == "text_delta" {
					event.Delta = update.Delta
				}
				emit(event)
			})
		}
		return c.model.Complete(ctx, history, c.tools.Definitions(), func(s string) {
			emit(
				agent.Event{
					Type:                  "message_update",
					Delta:                 s,
					AssistantMessageEvent: &agent.Update{Type: "text_delta", Delta: s},
				},
			)
		})
	}
	m, err := c.retry(ctx, emit, request)
	if !c.autoCompact || ctx.Err() != nil {
		return m, err
	}
	early := err == nil && c.earlyLength(m)
	if !early && !IsContextOverflow(err) {
		return m, err
	}
	if early {
		if failure := c.saveAttempt(m); failure != nil {
			return agent.Message{}, failure
		}
	}
	if failure := c.autoCompactHistory(ctx, "overflow", true, emit); failure != nil {
		if early {
			return agent.Message{}, fmt.Errorf("truncated response recovery: %w", failure)
		}
		return agent.Message{}, fmt.Errorf("overflow recovery: %w", errors.Join(err, failure))
	}
	m, err = c.retry(ctx, emit, request)
	if err == nil && c.earlyLength(m) {
		return agent.Message{}, errors.Join(
			errors.New("truncated response recovery failed after one compact-and-retry attempt"),
			c.saveAttempt(m),
		)
	}
	if IsContextOverflow(err) {
		return agent.Message{}, fmt.Errorf("context still exceeds the limit after compaction: %w", err)
	}
	return m, err
}
