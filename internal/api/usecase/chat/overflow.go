package chat

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

var overflow = regexp.MustCompile(`(?i)^(?:[\w .-]+: )?413(?:\s|:|$)|^[\w -]+ API error \(413\):|^400\s*(?:status code)?\s*\(no body\)|prompt (?:is )?too long|prompt exceeds max length|\brequest_too_large\b|decoded body exceeds \d+ bytes|input is too long for requested model|exceeds the context window|exceeds (?:the )?(?:model'?s )?maximum context length|context window exceeded|input token count.*exceeds the maximum|maximum prompt length is \d+|reduce the length of the messages|maximum context length is \d+ tokens|exceeds (?:the )?maximum allowed input length|input \(\d+ tokens\) is longer than the model'?s context length|exceeds the limit of \d+|exceeds the available context size|greater than the context length|context window exceeds limit|exceeded model token limit|too large for model with \d+ maximum context length|prompt has [\d,]+ tokens?, but the configured context size|model_context_window_exceeded|range of input length should be|context[_ ]length[_ ]exceeded|too many tokens|token limit exceeded`)
var rateLimit = regexp.MustCompile(`(?i)^(?:throttling error|service unavailable):|rate limit|too many requests|^(?:[\w .-]+: )?429\b`)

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
	emit(agent.Event{Type: "auto_compaction_start", Reason: reason})
	_, err := c.Compact(ctx, "")
	end := agent.Event{Type: "auto_compaction_end", Reason: reason, WillRetry: retry && err == nil}
	if err != nil {
		end.ErrorMessage = err.Error()
	}
	emit(end)
	return err
}
func (c *Chat) completeTurn(ctx context.Context, emit func(agent.Event)) (agent.Message, error) {
	request := func() (agent.Message, error) {
		partial := agent.Message{Role: "assistant", Content: []agent.Block{}, Timestamp: time.Now().UnixMilli()}
		emit(agent.Event{Type: "message_start", Message: &partial})
		if stream, ok := c.model.(interface {
			Stream(context.Context, []agent.Message, []agent.Tool, func(agent.Update)) (agent.Message, error)
		}); ok {
			return stream.Stream(ctx, c.history, c.tools.Definitions(), func(update agent.Update) {
				event := agent.Event{Type: "message_update", AssistantMessageEvent: &update, Message: update.Partial}
				if update.Type == "text_delta" {
					event.Delta = update.Delta
				}
				emit(event)
			})
		}
		return c.model.Complete(ctx, c.history, c.tools.Definitions(), func(s string) {
			emit(agent.Event{Type: "message_update", Delta: s, AssistantMessageEvent: &agent.Update{Type: "text_delta", Delta: s}})
		})
	}
	m, err := c.retry(ctx, emit, request)
	if !c.autoCompact || ctx.Err() != nil || !IsContextOverflow(err) {
		return m, err
	}
	if failure := c.autoCompactHistory(ctx, "overflow", true, emit); failure != nil {
		return agent.Message{}, fmt.Errorf("overflow recovery: %w", errors.Join(err, failure))
	}
	m, err = c.retry(ctx, emit, request)
	if IsContextOverflow(err) {
		return agent.Message{}, fmt.Errorf("context still exceeds the limit after compaction: %w", err)
	}
	return m, err
}
