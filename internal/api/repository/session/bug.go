package session

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/google/uuid"
)

// BugReport deliberately has no references to settings, credentials or provider requests.
type BugReport struct {
	Hint           string
	Provider       string
	Model          string
	Thinking       string
	IncludeSession bool
}

type failedTurn struct {
	EntryID    string `json:"entryId"`
	Timestamp  string `json:"timestamp"`
	StopReason string `json:"stopReason"`
}

type diagnostics struct {
	SchemaVersion         int          `json:"schemaVersion"`
	SessionID             string       `json:"sessionId"`
	EntryCount            int          `json:"entryCount"`
	AssistantMessageCount int          `json:"assistantMessageCount"`
	Assistant             []failedTurn `json:"assistant"`
}

func (l *Log) diagnostics() diagnostics {
	d := diagnostics{SchemaVersion: 1, SessionID: l.ID, EntryCount: len(l.entries), Assistant: []failedTurn{}}
	for i := range l.entries {
		e := &l.entries[i]
		if e.Type != "message" || e.Message == nil || e.Message.Role != "assistant" {
			continue
		}
		d.AssistantMessageCount++
		switch e.Message.StopReason {
		case "error", "aborted":
			d.Assistant = append(d.Assistant, failedTurn{e.ID, e.Timestamp, e.Message.StopReason})
		}
	}
	return d
}

func (l *Log) reportMetadata(id string, opts BugReport) map[string]any {
	var hint *string
	if text := strings.TrimSpace(opts.Hint); text != "" {
		hint = &text
	}
	return map[string]any{
		"schemaVersion": 1,
		"id":            id,
		"createdAt":     time.Now().UTC(),
		"hint":          hint,
		"environment":   map[string]string{"platform": runtime.GOOS, "arch": runtime.GOARCH, "go": runtime.Version()},
		"session": map[string]any{
			"id":              l.ID,
			"included":        opts.IncludeSession,
			"summaryIncluded": false,
			"messageCount":    len(l.History()),
		},
		"model":         map[string]string{"provider": opts.Provider, "id": opts.Model},
		"thinkingLevel": opts.Thinking,
	}
}

// ExportBugReport writes a private local archive. Only explicit opt-in adds the active branch.
func (l *Log) ExportBugReport(dir string, opts BugReport) (string, error) {
	if dir == "" {
		return "", errors.New("missing bug report directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "pi-bug-report-"+id.String()+".zip")
	err = writeExclusive(path, func(w io.Writer) error {
		archive := zip.NewWriter(w)
		return errors.Join(l.writeReport(archive, id.String(), opts), archive.Close())
	})
	if err != nil {
		return "", err
	}
	return path, nil
}

func (l *Log) writeReport(archive *zip.Writer, id string, opts BugReport) error {
	if err := writeReportJSON(archive, "report.json", l.reportMetadata(id, opts)); err != nil {
		return err
	}
	if err := writeReportJSON(archive, "diagnostics.json", l.diagnostics()); err != nil {
		return err
	}
	if !opts.IncludeSession {
		return nil
	}
	w, err := archive.Create("session.jsonl")
	if err != nil {
		return err
	}
	return l.encodeBranch(w)
}

func writeReportJSON(archive *zip.Writer, name string, value any) error {
	w, err := archive.Create(name)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}
