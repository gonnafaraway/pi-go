package tui

import (
	"io"

	tea "charm.land/bubbletea/v2"
)

// A child process or a password prompt needs the actual terminal handle.
type nativeInputCommand struct{ tea.ExecCommand }

func (c nativeInputCommand) SetStdin(in io.Reader) {
	if wrapped, ok := in.(interface{ originalInput() io.Reader }); ok {
		in = wrapped.originalInput()
	}
	c.ExecCommand.SetStdin(in)
}

func terminalExec(cmd tea.ExecCommand, fn tea.ExecCallback) tea.Cmd {
	return tea.Exec(nativeInputCommand{cmd}, fn)
}
