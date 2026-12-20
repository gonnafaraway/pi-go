package tui

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type branchPicker struct {
	previous     *treePicker
	target       string
	editing      bool
	instructions string
	row          *treeRow
	cancelled    bool
}

type branchResult struct {
	picker  *treePicker
	move    *session.BranchMove
	summary chat.Summary
	err     error
}

func (s *screen) chooseSummary(previous *treePicker, id string) {
	rows := []treeRow{
		{"skip", "No summary"},
		{"summarize", "Summarize"},
		{"custom", "Summarize with custom instructions"},
	}
	s.picker = &treePicker{
		command: "Summarize the branch you are leaving?",
		rows:    rows,
		visible: rows,
		branch: &branchPicker{
			previous: previous,
			target:   id,
		},
		hint: "Summarizing calls the current model and may incur charges. Esc returns to the tree.",
	}
}

func (b *branchPicker) insert(text string) {
	b.instructions += strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(safe(text))
	b.row.text = b.instructions + "▏"
}

func (s *screen) branchKey(key tea.KeyPressMsg) tea.Cmd {
	p := s.picker
	b := p.branch
	if p.loading {
		if s.keys.selection(key.String()) == "esc" {
			b.cancelled = true
			p.cancel()
			p.command = "Cancelling summary…"
		}
		return nil
	}
	if s.keys.selection(key.String()) == "esc" {
		if b.editing {
			s.chooseSummary(b.previous, b.target)
			s.picker.cursor = 2
		} else {
			s.picker = b.previous
		}
		return nil
	}
	if b.editing {
		switch s.keys.selection(key.String()) {
		case "enter":
			return s.startBranchSummary(p)
		case "backspace":
			_, size := utf8.DecodeLastRuneInString(b.instructions)
			b.instructions = b.instructions[:len(b.instructions)-size]
			b.insert("")
		default:
			b.insert(key.Text)
		}
		return nil
	}
	switch s.keys.selection(key.String()) {
	case "up":
		p.cursor = max(0, p.cursor-1)
	case "down":
		p.cursor = min(len(p.visible)-1, p.cursor+1)
	case "enter":
		switch p.visible[p.cursor].id {
		case "skip":
			s.picker = nil
			if err := s.navigate("/tree", b.target); err != nil {
				s.status = safe(err.Error())
			}
		case "summarize":
			return s.startBranchSummary(p)
		case "custom":
			b.editing = true
			p.command = "Custom summarization instructions"
			p.visible = []treeRow{{text: "▏"}}
			b.row = &p.visible[0]
			p.cursor = 0
			p.hint = "Enter summarize   Esc back"
		}
	}
	return nil
}

func (s *screen) startBranchSummary(p *treePicker) tea.Cmd {
	b := p.branch
	move, err := s.log.PlanMove(b.target)
	if err != nil {
		p.hint = safe(err.Error())
		return nil
	}
	if len(move.Messages) == 0 {
		s.picker = nil
		if err := s.navigate("/tree", b.target); err != nil {
			s.status = safe(err.Error())
		}
		return nil
	}
	ctx, cancel := context.WithCancel(s.ctx)
	p.loading = true
	p.cancel = cancel
	p.command = "Summarizing branch…"
	p.visible = nil
	p.hint = "Esc cancel"
	reserve := s.options.BranchSummary.ReserveTokens
	instructions := strings.TrimSpace(b.instructions)
	conversation := s.chat
	return func() tea.Msg {
		defer cancel()
		result, err := conversation.SummarizeBranch(ctx, move.Messages, reserve, instructions)
		return branchResult{p, move, result, err}
	}
}

func (s *screen) completeBranch(result branchResult) {
	if s.picker != result.picker {
		return
	}
	b := result.picker.branch
	result.picker.cancel()
	s.picker = b.previous
	if b.cancelled || errors.Is(result.err, context.Canceled) {
		s.picker.hint = "Summary cancelled. The active branch is unchanged."
		return
	}
	if result.err == nil {
		result.err = result.move.Commit(result.summary.Text, result.summary.Usage)
	}
	if result.err != nil {
		s.picker.hint = safe(result.err.Error())
		return
	}
	s.picker = nil
	s.selectLog(s.log)
	s.editor.SetValue(result.move.Draft)
	s.status = "Branch summary saved"
}
