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
	reserve, keep := c.reserveTokens, c.keepTokens
	if c.tokenLimits != nil {
		reserve, keep = c.tokenLimits()
	} else if reserve <= 0 {
		reserve = min(16384, window/4)
	}
	before := c.contextTokens()
	if before <= window-min(reserve, window-1) {
		return nil
	}
	if c.tokenLimits == nil && keep <= 0 {
		keep = 20000
	}
	cut := thresholdCut(c.history, keep)
	if cut == 0 {
		return nil
	}
	emit(agent.Event{Type: "compaction_start", Reason: "threshold"})
	result, err := c.compactAt(ctx, "", cut, before)
	emit(compactionEnd(result, "threshold", false, err))
	return err
}

// thresholdCut counts back from the end of the transcript, keeping the
// requested recent history intact. A result always stays with its tool call.
func thresholdCut(history []agent.Message, keep int) int {
	first := 0
	if len(history) > 0 && history[0].Role == "system" {
		first++
	}
	recent, candidate := 0, 0
	for i := len(history) - 1; i > first; i-- {
		if history[i].Role != "toolResult" {
			candidate = i
		}
		recent += estimate(history[i : i+1])
		if recent < keep {
			continue
		}
		if candidate == 0 {
			// Even the trailing results alone exceed the budget.
			candidate = i - 1
			for candidate > first && history[candidate].Role == "toolResult" {
				candidate--
			}
		}
		if candidate <= first {
			return 0
		}
		if candidate == first+1 && isPreviousSummary(history[first]) {
			return 0
		}
		return candidate
	}
	return 0
}

func isPreviousSummary(m agent.Message) bool {
	return m.Role == "user" && m.Timestamp == 0 && len(m.Content) > 0 &&
		strings.HasPrefix(m.Content[0].Text, "Summary of previous conversation:")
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
		if i == first+1 && isPreviousSummary(c.history[first]) {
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
	return c.compactAt(ctx, instructions, cut, before)
}

func (c *Chat) compactAt(ctx context.Context, instructions string, cut, before int) (Compaction, error) {
	log, ok := c.log.(summaryJournal)
	if !ok {
		return Compaction{}, errors.New("journal does not support compaction")
	}
	response, err := c.summarizeCompaction(ctx, cut, instructions)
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

func startsTurn(m agent.Message) bool {
	switch m.Role {
	case "user", "bashExecution", "custom", "branchSummary", "compactionSummary":
		return !isPreviousSummary(m)
	default:
		return false
	}
}

// When the retained tail starts inside a turn, Pi summarizes earlier turns
// and the partial turn separately. Neither request sees the retained suffix.
func (c *Chat) summarizeCompaction(ctx context.Context, cut int, instructions string) (Summary, error) {
	const purpose = "Summarize this conversation for a coding agent resuming work. Preserve the goal, constraints, decisions, changed paths, tests and remaining tasks."
	const prefixPurpose = "Summarize the beginning of an ongoing turn. Use the headings ## Original Request, ## Progress So Far and ## Context Needed to Continue. Include only facts already shown. Later messages are retained separately."
	start := cut
	for start >= 0 && !startsTurn(c.history[start]) {
		start--
	}
	if start < 0 || start == cut {
		return c.summarize(ctx, c.history[:cut], purpose, instructions)
	}
	previous := c.history[:start]
	if len(previous) > 0 && previous[0].Role == "system" {
		previous = previous[1:]
	}
	history := Summary{Text: "No prior history."}
	switch {
	case len(previous) == 1 && isPreviousSummary(previous[0]):
		history.Text = strings.TrimSpace(
			strings.TrimPrefix(previous[0].Content[0].Text, "Summary of previous conversation:"),
		)
	case len(previous) > 0:
		var err error
		history, err = c.summarize(ctx, previous, purpose, instructions)
		if err != nil {
			return Summary{}, err
		}
	}
	prefix, err := c.summarize(ctx, c.history[start:cut], prefixPurpose, instructions)
	if err != nil {
		return Summary{}, err
	}
	result := Summary{Text: history.Text + "\n\n---\n\n**Turn Context (split turn):**\n\n" + prefix.Text}
	if history.Usage != nil || prefix.Usage != nil {
		result.Usage = new(agent.Usage)
		result.Usage.Add(history.Usage)
		result.Usage.Add(prefix.Usage)
	}
	return result, nil
}
