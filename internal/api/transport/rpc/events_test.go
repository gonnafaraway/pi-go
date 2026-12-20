package rpc

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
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
