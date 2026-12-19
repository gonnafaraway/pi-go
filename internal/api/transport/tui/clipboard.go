package tui

import (
	"encoding/base64"
	"os"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type clipboardResult struct{ err error }

func (s *screen) copyReply() tea.Cmd {
	if s.cancel != nil {
		s.status = "Wait for the current turn to finish"
		return nil
	}
	text := agent.LastAssistantText(s.chat.History())
	if text == "" {
		s.status = "No agent messages to copy yet"
		return nil
	}
	return s.copyText(text)
}

func (s *screen) copyText(text string) tea.Cmd {
	if strings.ContainsRune(text, 0) {
		s.status = "Cannot copy text containing NUL"
		return nil
	}
	remote := os.Getenv("PI_CLIPBOARD_OSC52") == "1" || os.Getenv("SSH_CONNECTION") != "" ||
		os.Getenv("SSH_CLIENT") != "" ||
		os.Getenv("MOSH_CONNECTION") != ""
	headless := runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" &&
		os.Getenv("TERMUX_VERSION") == ""
	if remote || headless {
		if base64.StdEncoding.EncodedLen(len(text)) > 100000 {
			s.status = "Text exceeds the OSC 52 size limit"
			return nil
		}
		s.status = "Sent clipboard request to terminal"
		return tea.SetClipboard(text)
	}
	return func() tea.Msg { return clipboardResult{err: clipboard.WriteAll(text)} }
}
