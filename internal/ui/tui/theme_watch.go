package tui

import (
	"context"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type themeUpdate struct {
	source *themeWatcher
	colors palette
}

type themeWatcher struct {
	path, name string
	previous   os.FileInfo
	cancel     context.CancelFunc
}

func (s *screen) monitorTheme() {
	if s.watcher != nil {
		s.watcher.cancel()
		s.watcher = nil
	}
	if s.send == nil {
		return
	}
	name, alt, pair := strings.Cut(s.options.Theme, "/")
	if pair && s.dark {
		name = alt
	}
	switch name {
	case "", "system", "light", "dark":
		return
	}
	path := themePath(themeDir(s.options), name, s.options.ThemeFiles)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	w := &themeWatcher{name: name, path: path, previous: info, cancel: cancel}
	s.watcher = w
	go w.run(ctx, s.send)
}

func (w *themeWatcher) run(ctx context.Context, send func(tea.Msg)) {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if colors := w.poll(); colors != nil {
				send(themeUpdate{source: w, colors: colors})
			}
		}
	}
}

// Editors may replace the whole file or briefly write invalid JSON. Retain the
// last good palette until a complete replacement is available.
func (w *themeWatcher) poll() palette {
	info, err := os.Stat(w.path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	old := w.previous
	if old != nil && old.ModTime().Equal(info.ModTime()) && old.Size() == info.Size() && os.SameFile(old, info) {
		return nil
	}
	data, err := os.ReadFile(w.path)
	if err != nil {
		return nil
	}
	w.previous = info
	colors, err := parsePalette(w.name, data)
	if err != nil {
		return nil
	}
	return colors
}
