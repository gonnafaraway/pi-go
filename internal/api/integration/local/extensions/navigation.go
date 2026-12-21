package extensions

import (
	"context"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func (s *Set) HasSessionEvents() bool {
	for _, rt := range s.modules {
		for _, name := range rt.events {
			if strings.HasPrefix(name, "session_") || name == "resources_discover" {
				return true
			}
		}
	}
	return false
}

func (s *Set) SessionEvent(ctx context.Context, event chat.SessionEvent) (chat.SessionDecision, []string) {
	var notes []string
	var result chat.SessionDecision
	for _, rt := range s.modules {
		if !slices.Contains(rt.events, event.Type) {
			continue
		}
		var decision *chat.SessionDecision
		lines, err := rt.call(ctx, sessionPayload(event), &decision)
		notes = append(notes, lines...)
		if err != nil {
			notes = append(notes, err.Error())
			continue
		}
		if decision != nil {
			result = *decision
			if result.Cancel {
				break
			}
		}
	}
	return result, notes
}

func sessionPayload(event chat.SessionEvent) object {
	data := object{"type": event.Type}
	if event.Reason != "" {
		data["reason"] = event.Reason
	}
	if event.TargetSessionFile != "" {
		data["targetSessionFile"] = event.TargetSessionFile
	}
	if event.PreviousSessionFile != "" {
		data["previousSessionFile"] = event.PreviousSessionFile
	}
	if event.Type == "session_before_fork" {
		data["entryId"] = event.EntryID
		data["position"] = event.Position
	}
	if event.Preparation != nil {
		data["preparation"] = event.Preparation
		data["signal"] = object{"aborted": false}
	}
	if change := event.Tree; change != nil {
		data["oldLeafId"] = change.OldLeafID
		data["newLeafId"] = change.NewLeafID
		if change.SummaryEntry != nil {
			data["summaryEntry"] = change.SummaryEntry
			data["fromExtension"] = change.FromExtension
		}
	}
	return data
}
