package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/sharing"
)

type shareResult struct {
	link string
	err  error
}

func (s *screen) prepareShare(arg string) error {
	preference := s.options.SessionShareDestination
	if arg != "" {
		preference = arg
	}
	var access sharing.RadiusAccess
	if preference != "gist" {
		reg, err := env.LoadRegistry(s.options.AgentDir)
		if err != nil {
			return err
		}
		if reg.Custom["radius"].BaseURL == "" {
			endpoint, err := reg.Resolve("radius", "", "")
			if err != nil {
				return err
			}
			access = sharing.RadiusAccess{BaseURL: endpoint.URL, Key: endpoint.Key, Token: endpoint.Token}
		}
	}
	dest, err := sharing.New(preference, access)
	if err != nil {
		return err
	}
	s.pendingShare = &dest
	if dest.Radius() {
		s.note(
			"Share this branch with your Radius organization at " + dest.Origin() + "? Includes raw messages, tool results, system prompt and tool definitions. Check for secrets first.",
		)
	} else {
		s.note(
			"Share this branch as a secret GitHub gist? Anyone with the link can read the HTML, including tool results. Check for secrets first.",
		)
	}
	s.status = "Y to upload   Any other key cancels"
	return nil
}

func (s *screen) shareKey(key tea.KeyPressMsg) tea.Cmd {
	if s.shareCancel != nil {
		if key.String() == "esc" || key.String() == "ctrl+c" {
			s.shareCancel()
		}
		return nil
	}
	dest := *s.pendingShare
	s.pendingShare = nil
	if !strings.EqualFold(key.String(), "y") {
		s.status = "Share cancelled"
		return nil
	}
	ctx, cancel := context.WithTimeout(s.ctx, 2*time.Minute)
	s.shareCancel = cancel
	s.status = "Uploading session…   Esc cancel"
	log := s.log
	system := s.options.System
	if current, ok := s.model.(interface{ SystemPrompt() string }); ok {
		system = current.SystemPrompt()
	}
	tools := s.chat.ToolDefinitions()
	return func() tea.Msg {
		defer cancel()
		dir, err := os.MkdirTemp("", "pi-share-*")
		if err != nil {
			return shareResult{err: err}
		}
		defer func() { _ = os.RemoveAll(dir) }()
		var path string
		if dest.Radius() {
			path = filepath.Join(dir, "session.jsonl")
			err = log.ExportShare(path, system, tools)
		} else {
			path, err = log.Export(filepath.Join(dir, "session.html"))
		}
		if err != nil {
			return shareResult{err: err}
		}
		if err = ctx.Err(); err != nil {
			return shareResult{err: err}
		}
		link, err := dest.Upload(ctx, path)
		return shareResult{link, err}
	}
}

func (s *screen) shareDone(result shareResult) {
	s.shareCancel = nil
	if result.err != nil {
		s.status = "Share failed: " + safe(result.err.Error())
		if errors.Is(result.err, context.Canceled) {
			s.status = "Share cancelled"
		}
		return
	}
	s.status = "Shared session"
	s.note(result.link)
}
