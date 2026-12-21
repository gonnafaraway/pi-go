package modelstore

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPublicationRejectsStaleSnapshots(t *testing.T) {
	dir := t.TempDir()
	first, second := Open(dir), Open(dir)
	ctx := t.Context()
	put := func(s *Store, id string, before json.RawMessage, next string, want bool) {
		t.Helper()
		ok, err := s.Publish(ctx, id, before, json.RawMessage(next))
		if err != nil || ok != want {
			t.Fatal(id, ok, err)
		}
	}
	raw := `{"models":[{"id":"a","label":"A&B"},{"id":"a","type":"image"}],"checkedAt":1}`
	put(first, "other", nil, raw, true)
	put(first, "demo", nil, raw, true)
	stored, err := second.Published([]string{"demo"})
	if err != nil || len(stored) != 1 {
		t.Fatal(err)
	}
	put(second, "demo", stored["demo"], `{"models":[{"id":"new"}]}`, true)
	put(first, "demo", stored["demo"], "null", false)
	latest, err := first.Published([]string{"demo", "other"})
	if err != nil || latest["other"] == nil ||
		!sameEntry(latest["demo"], json.RawMessage(`{"models":[{"id":"new"}]}`)) {
		t.Fatal(err)
	}
	for _, invalid := range []string{`{}`, `{"models":[{"id":"a"},{"id":"a"}]}`, `{"models":[{}]}`, `{"models":null}`} {
		if ok, err := first.Publish(ctx, "demo", latest["demo"], json.RawMessage(invalid)); ok || err == nil {
			t.Fatal(invalid)
		}
	}
	put(first, "demo", latest["demo"], "null", true)
	snapshot, err := second.Published([]string{"demo", "other"})
	if err != nil || len(snapshot) != 1 || !sameEntry(snapshot["other"], json.RawMessage(raw)) {
		t.Fatal(err)
	}
}

func TestPublicationPreservesInvalidFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models-store.json")
	if err := os.WriteFile(path, []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := Open(dir)
	if _, err := s.Publish(
		t.Context(),
		"demo",
		nil,
		json.RawMessage(`{"models":[]}`),
	); !errors.Is(
		err,
		errInvalidCache,
	) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "broken" {
		t.Fatal(string(data), err)
	}
}
