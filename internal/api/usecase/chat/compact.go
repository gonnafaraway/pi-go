package chat

import (
	"context"
	"errors"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

var errTooShort = errors.New("no safe compaction boundary")

type Compaction = agent.Compaction

type summaryJournal interface {
	SaveCompaction(int, agent.Compaction) (string, error)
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

func (c *Chat) AutoCompact() bool { return c.autoCompact }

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
	for first < len(history) && (history[first].Role == "system" || isPreviousSummary(history[first])) {
		first++
	}
	recent, candidate := 0, 0
	for i := len(history) - 1; i > first; i-- {
		m := &history[i]
		if m.Role == "assistant" || startsTurn(*m) {
			candidate = i
		}
		n := m.EstimatedTokens()
		if n == 0 {
			continue
		}
		recent += n
		if recent < keep {
			continue
		}
		if candidate != 0 {
			return candidate
		}
		// If only tool results fit, retain the assistant that requested them.
		for j := i - 1; j > first; j-- {
			if history[j].Role == "assistant" || startsTurn(history[j]) {
				return j
			}
		}
		return 0
	}
	return 0
}

func isPreviousSummary(m agent.Message) bool {
	return m.Summary != nil && m.Summary.Role == "compactionSummary"
}

// Compact uses the same retention budget for manual and threshold compaction.
// A failed model request or journal write leaves the active context untouched.
func (c *Chat) Compact(ctx context.Context, instructions string) (Compaction, error) {
	before := c.contextTokens()
	keep := c.keepTokens
	if c.tokenLimits != nil {
		_, keep = c.tokenLimits()
	} else if keep <= 0 {
		keep = 20000
	}
	cut := thresholdCut(c.history, keep)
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
	if response.Usage == nil {
		response.Usage = &agent.Usage{Cost: &agent.Cost{}}
	}
	files := agent.CompactedFiles(c.history[:cut])
	result := Compaction{
		Summary:      response.Text + files.Suffix(),
		TokensBefore: before,
		Usage:        response.Usage,
		Details:      &files,
	}
	firstKept, err := log.SaveCompaction(len(c.history)-cut, result)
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
	result.FirstKeptEntryID = firstKept
	result.Kept = slices.Clone(c.history[min(start, len(c.history)):])
	result.EstimatedTokensAfter = estimate(c.history)
	return result, nil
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
	// Prompt changes are carried by the checkpoint, never by the summarizer.
	conversation := func(messages []agent.Message) []agent.Message {
		return slices.DeleteFunc(slices.Clone(messages), func(m agent.Message) bool { return m.Role == "system" })
	}
	if start < 0 || start == cut {
		return c.summarize(ctx, conversation(c.history[:cut]), purpose, instructions)
	}
	previous := conversation(c.history[:start])
	history := Summary{Text: "No prior history."}
	switch {
	case len(previous) == 1 && isPreviousSummary(previous[0]):
		history.Text = previous[0].Summary.Summary
	case len(previous) > 0:
		var err error
		history, err = c.summarize(ctx, previous, purpose, instructions)
		if err != nil {
			return Summary{}, err
		}
	}
	prefix, err := c.summarize(ctx, conversation(c.history[start:cut]), prefixPurpose, instructions)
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
