package coding

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/gofrs/flock"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
)

// Workspace owns one desktop journal. Its caller serializes access across requests.
type Workspace struct {
	socket    llm.CodexSession
	model     string
	tools     bool
	factory   Factory
	lock      *flock.Flock
	directory string
	log       *session.Log
}

func (f Factory) OpenWorkspace(directory string) (*Workspace, error) {
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, err
	}
	lock := flock.New(filepath.Join(directory, ".open"))
	ok, err := lock.TryLock()
	if err != nil || !ok {
		_ = lock.Close()
		if err == nil {
			err = errors.New("this desktop workspace is already open")
		}
		return nil, err
	}
	log, _, err := session.Open(directory, "", true, false)
	if err != nil {
		_ = lock.Close()
		return nil, err
	}
	return &Workspace{factory: f, directory: directory, log: log, lock: lock}, nil
}

func (w *Workspace) Close() error {
	w.socket.Close()
	return w.lock.Close()
}

func (w *Workspace) History() []agent.Message { return w.log.History() }

func (w *Workspace) Reset() error {
	log, _, err := session.Open(w.directory, "", false, false)
	if err != nil {
		return err
	}
	w.socket.Reset()
	w.log = log
	return nil
}

// Prompt reloads the user's model profile for each turn. No project integrations
// or tools are activated implicitly by a desktop launch.
func (w *Workspace) Prompt(ctx context.Context, text, model string, tools bool, emit func(agent.Event)) error {
	args := []string{
		"--offline",
		"--no-approve",
		"--no-extensions",
		"--no-mcp",
		"--no-skills",
		"--no-prompt-templates",
		"--no-context-files",
		"--print",
	}
	if !tools {
		args = append(args, "--no-tools")
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	startup := NewStartup()
	o, err := startup.Parse(ctx, args, io.Discard, nil, nil)
	if err != nil {
		return err
	}
	if o.Model == "" {
		return errors.New("choose a model")
	}
	if w.model != o.Model || w.tools != tools {
		w.socket.Reset()
		w.model, w.tools = o.Model, tools
	}
	active, err := w.factory.Open(ctx, startup, o, io.Discard, false, w.log, &w.socket)
	if err != nil {
		return err
	}
	defer active.Close()
	return active.Chat.Prompt(ctx, text, emit)
}
