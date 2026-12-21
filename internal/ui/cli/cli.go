// Package cli renders streaming text and JSON Lines.
package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/usecase/chat"
)

type Input struct {
	MetricsFile, TaskID, ExpectedTools, VerifyCommand string
	Shell                                             func(context.Context, string) (agent.ShellResult, error)
	Mode, Prompt, Provider, Model, AgentDir           string
	Print                                             bool
	Images                                            []agent.Block
}

func Run(ctx context.Context, o Input, in *os.File, out, stderr io.Writer, c *chat.Chat, file string) error {
	info, err := in.Stat()
	if err != nil {
		return err
	}
	piped := info.Mode()&os.ModeCharDevice == 0
	if piped {
		data, err := io.ReadAll(in)
		if err != nil {
			return err
		}
		o.Prompt = strings.TrimSpace(string(data) + "\n" + o.Prompt)
	}
	once := piped || o.Print || o.Mode == "json"
	if once && o.Prompt == "" {
		return errors.New("expected prompt or piped input")
	}
	enc := json.NewEncoder(out)
	var writeErr error
	emit := func(e agent.Event) {
		if writeErr != nil {
			return
		}
		if o.Mode == "json" {
			writeErr = enc.Encode(e.Wire())
			return
		}
		switch e.Type {
		case "auto_retry_start":
			_, _ = fmt.Fprintf(stderr, "Retry %d/%d in %d ms\n", e.Attempt, e.MaxAttempts, e.DelayMS)
		case "extension_notify":
			_, writeErr = fmt.Fprintln(out, e.Delta)
		case "message_update":
			_, writeErr = fmt.Fprint(out, e.Delta)
		case "tool_execution_start":
			_, _ = fmt.Fprintf(stderr, "\n[%s] %s\n", e.ToolName, e.Args)
		case "tool_execution_end":
			if e.IsError {
				_, _ = fmt.Fprintf(stderr, "[%s failed] %q\n", e.ToolName, e.Result.Content[0].Text)
			}
		case "agent_end":
			_, writeErr = fmt.Fprintln(out)
		}
	}
	scan := bufio.NewScanner(in)
	scan.Buffer(nil, 8<<20)
	line := o.Prompt
	if !once {
		_, _ = fmt.Fprintf(stderr, "Pi Go · %s/%s · /help\n", o.Provider, o.Model)
	}
	for {
		if line != "" {
			if err := o.task(ctx, emit, func(ctx context.Context, send func(agent.Event)) error {
				return c.PromptWithImages(ctx, line, o.Images, send, nil)
			}); err != nil {
				return err
			}
			o.Images = nil
			if writeErr != nil {
				return writeErr
			}
			if once {
				return nil
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_, _ = fmt.Fprint(stderr, "\n> ")
		if !scan.Scan() {
			return scan.Err()
		}
		line = strings.TrimSpace(scan.Text())
		if cmd, arg, _ := strings.Cut(line, " "); cmd == "/trust" {
			result, err := config.TrustCommand(ctx, o.AgentDir, strings.TrimSpace(arg))
			if err != nil {
				_, _ = fmt.Fprintln(stderr, err)
			} else {
				_, _ = fmt.Fprintln(stderr, result)
			}
			line = ""
			continue
		}
		switch line {
		case "/quit", "/exit":
			return nil
		case "/retry":
			if err := c.Continue(ctx, emit, nil); err != nil {
				_, _ = fmt.Fprintln(stderr, err)
			}
			line = ""
		case "/reload":
			if err := c.Reload(ctx); err != nil {
				_, _ = fmt.Fprintln(stderr, err)
			} else {
				_, _ = fmt.Fprintln(stderr, "Reloaded resources")
			}
			line = ""
		case "/compact":
			result, err := c.Compact(ctx, "")
			if err != nil {
				_, _ = fmt.Fprintln(stderr, err)
			} else {
				_, _ = fmt.Fprintln(stderr, result.Summary)
			}
			line = ""
		case "/help":
			_, _ = fmt.Fprintln(stderr, "/retry  /reload  /trust  /session  /history  /compact  /quit")
			line = ""
		case "/session":
			_, _ = fmt.Fprintln(stderr, file)
			line = ""
		case "/history":
			for _, m := range c.History() {
				for _, b := range m.Content {
					if b.Type == "text" {
						_, _ = fmt.Fprintf(out, "%s: %s\n", m.Role, b.Text)
					}
				}
			}
			line = ""
		}
	}
}
