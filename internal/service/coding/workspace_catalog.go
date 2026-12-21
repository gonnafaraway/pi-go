package coding

import (
	"context"
	"io"
	"os"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
)

// Models uses only the local profile. Never serialize headers or credentials to a window.
func (w *Workspace) Models(ctx context.Context) ([]string, error) {
	registry, err := NewStartup().ModelRegistry(ctx, config.Options{Offline: true}, io.Discard)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, p := range registry.ChatProviders() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !registry.Has(p) || !registry.Authenticated(p) {
			continue
		}
		for m := range registry.ChatModels(p) {
			names = append(names, p+"/"+m.ID)
		}
	}
	return names, nil
}

func (w *Workspace) Sessions(ctx context.Context) (string, []agent.SessionSummary, error) {
	rows, err := session.List(ctx, w.directory)
	if err != nil {
		return "", nil, err
	}
	entries := make([]agent.SessionSummary, 0, len(rows))
	for _, row := range rows {
		title := row.Name
		if title == "" {
			title = row.First
		}
		title = strings.Join(strings.Fields(title), " ")
		if runes := []rune(title); len(runes) > 72 {
			title = string(runes[:71]) + "…"
		}
		if title == "" {
			title = "Untitled chat"
		}
		entries = append(entries, agent.SessionSummary{ID: row.ID, Title: title, Count: row.Count})
	}
	return w.log.ID, entries, nil
}

// Resume only accepts a full ID from this project's index. A CLI session selector
// would also accept arbitrary paths, prefixes and sessions from other projects.
func (w *Workspace) Resume(ctx context.Context, id string) error {
	rows, err := session.List(ctx, w.directory)
	if err != nil {
		return err
	}
	var path string
	for _, row := range rows {
		if row.ID == id {
			if path != "" {
				return os.ErrNotExist
			}
			path = row.Path
		}
	}
	if path == "" {
		return os.ErrNotExist
	}
	log, err := session.LoadContext(ctx, path)
	if err != nil {
		return err
	}
	if log.ID != id {
		return os.ErrNotExist
	}
	w.socket.Reset()
	w.log = log
	return nil
}
