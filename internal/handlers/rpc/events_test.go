package rpc

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
)

func TestEntryEventsDoNotDuplicateMessages(t *testing.T) {
	log := new(session.Log)
	var out bytes.Buffer
	srv := server{state: State{Log: log}, enc: json.NewEncoder(&out)}
	if err := log.Append(agent.Message{Role: "user", Content: agent.Text("hello")}); err != nil {
		t.Fatal(err)
	}
	if err := log.AppendCustom("counter", json.RawMessage(`{"value":7}`)); err != nil {
		t.Fatal(err)
	}
	if err := log.Rename("named"); err != nil {
		t.Fatal(err)
	}
	srv.publishEntries()
	srv.publishEntries()
	dec := json.NewDecoder(&out)
	var entry struct {
		Type  string
		Entry session.Entry
	}
	if err := dec.Decode(&entry); err != nil || entry.Type != "entry_appended" || entry.Entry.CustomType != "counter" {
		t.Fatal(entry, err)
	}
	var change object
	if err := dec.Decode(
		&change,
	); err != nil || change["type"] != "session_info_changed" || change["name"] != "named" ||
		dec.More() {
		t.Fatal("duplicate journal events", change, err)
	}
}

func TestSessionErrors(t *testing.T) {
	srv := server{state: State{Log: new(session.Log)}}
	for _, tc := range []struct {
		req  request
		want string
	}{
		{request{Type: "get_entries", Since: new("")}, "Entry not found: "},
		{request{Type: "get_entries", Since: new("absent")}, "Entry not found: absent"},
		{request{Type: "clone"}, "Cannot clone session: no current entry selected"},
		{request{Type: "set_session_name", Name: "  "}, "Session name cannot be empty"},
	} {
		if _, err := srv.sessionCommand(t.Context(), tc.req); err == nil || err.Error() != tc.want {
			t.Errorf("%s: got %v, want %s", tc.req.Type, err, tc.want)
		}
	}
}
