package chat

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

var errTooShort = errors.New("no safe compaction boundary")

type Compaction = agent.Compaction

type summaryJournal interface {
	SaveSummary(string, int, int, *agent.Usage) (string, error)
	History() []agent.Message
}

func (c *Chat) SetCompaction(window int, enabled bool) {
	if window > 0 {
		c.dynamicWindow = false
		c.contextWindow = window
	}
	if c.contextWindow == 0 {
		c.contextWindow = 128000
	}
	c.autoCompact = enabled
}

// ConfigureCompaction follows model changes unless a fixed context window was supplied.
func (c *Chat) ConfigureCompaction(window, reserve, keep int, enabled bool) {
	c.SetCompaction(window, enabled)
	c.dynamicWindow = window == 0
	c.reserveTokens = reserve
	c.keepTokens = keep
}

// SetTokenLimits resolves per-model settings again after a model switch.
func (c *Chat) SetTokenLimits(fn func() (int, int)) { c.tokenLimits = fn }

func (c *Chat) compactIfNeeded(ctx context.Context, emit func(agent.Event)) error {
	if !c.autoCompact {
		return nil
	}
	window := c.window()
	reserve := c.reserveTokens
	if c.tokenLimits != nil {
		reserve, _ = c.tokenLimits()
	} else if reserve <= 0 {
		reserve = min(16384, window/4)
	}
	if c.contextTokens() <= window-min(reserve, window-1) {
		return nil
	}
	err := c.autoCompactHistory(ctx, "threshold", false, emit)
	if errors.Is(err, errTooShort) {
		return nil
	}
	return err
}

func (c *Chat) AutoCompact() bool { return c.autoCompact }

func estimate(messages []agent.Message) int {
	total := 0
	for _, m := range messages {
		total += 4
		for _, b := range m.Content {
			total += (len(b.Text) + len(b.Thinking) + len(b.Arguments) + len(b.Name) + 3) / 4
			if b.Type == "image" {
				total += 1600
			}
		}
	}
	return total
}

// Compact retains complete tool-call groups, including the latest group in a split turn. A failed model request or journal
// write leaves the active context untouched.
func (c *Chat) Compact(ctx context.Context, instructions string) (Compaction, error) {
	log, ok := c.log.(summaryJournal)
	if !ok {
		return Compaction{}, errors.New("journal does not support compaction")
	}
	before := c.contextTokens()
	keep := c.keepTokens
	if c.tokenLimits != nil {
		_, keep = c.tokenLimits()
	} else if keep <= 0 {
		keep = 20000
	}
	target := min(keep, before/2)
	first := 0
	if len(c.history) > 0 && c.history[0].Role == "system" {
		first = 1
	}
	cut, recent, split := 0, 0, 0
	for i := len(c.history) - 1; i > first; i-- {
		recent += estimate(c.history[i : i+1])
		if c.history[i].Role != "user" {
			if c.history[i].Role == "assistant" && c.history[i-1].Role == "toolResult" {
				if split == 0 || recent <= target {
					split = i
				}
			}
			continue
		}
		if i == first+1 && c.history[first].Role == "user" && c.history[first].Timestamp == 0 &&
			len(c.history[first].Content) > 0 &&
			strings.HasPrefix(c.history[first].Content[0].Text, "Summary of previous conversation:") {
			break
		}
		cut = i
		if recent >= target {
			break
		}
	}
	if cut == 0 {
		cut = split
	}
	if cut == 0 {
		return Compaction{}, errTooShort
	}
	purpose := "Summarize this conversation for a coding agent resuming work. Preserve the goal, constraints, decisions, changed paths, tests and remaining tasks."
	response, err := c.summarize(ctx, c.history[:cut], purpose, instructions)
	if err != nil {
		return Compaction{}, err
	}
	summary := response.Text
	firstKept, err := log.SaveSummary(summary, len(c.history)-cut, before, response.Usage)
	if err != nil {
		return Compaction{}, err
	}
	c.history = log.History()
	start := 1
	if len(c.history) > 0 && c.history[0].Role == "system" {
		start++
	}
	c.usageStart = len(c.history)
	c.awaitingUsage = true
	return Compaction{
		Summary:              summary,
		Kept:                 slices.Clone(c.history[min(start, len(c.history)):]),
		TokensBefore:         before,
		EstimatedTokensAfter: estimate(c.history),
		FirstKeptEntryID:     firstKept,
		Usage:                response.Usage,
	}, nil
}
