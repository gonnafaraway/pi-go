package agent

import "fmt"

type ShellResult struct {
	Output          string `json:"output"`
	ExitCode        *int   `json:"exitCode,omitempty"`
	Cancelled       bool   `json:"cancelled"`
	Truncated       bool   `json:"truncated"`
	FullOutputPath  string `json:"fullOutputPath,omitempty"`
	FullOutputError string `json:"fullOutputError,omitempty"`
}

func (r ShellResult) Transcript(command string) string {
	text := "Ran `" + command + "`\n"
	if r.Output != "" {
		text += "```\n" + r.Output + "\n```"
	} else {
		text += "(no output)"
	}
	if r.Cancelled {
		text += "\n\n(command cancelled)"
	} else if r.ExitCode != nil && *r.ExitCode != 0 {
		text += fmt.Sprintf("\n\nCommand exited with code %d", *r.ExitCode)
	}
	if r.Truncated {
		text += "\n\n[Output truncated"
		if r.FullOutputPath != "" {
			text += ". Full output: " + r.FullOutputPath
		} else if r.FullOutputError != "" {
			text += ". " + r.FullOutputError
		}
		text += "]"
	}
	return text
}
