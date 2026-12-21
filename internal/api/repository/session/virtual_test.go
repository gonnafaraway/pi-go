package session

import (
	"encoding/json"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func TestVirtualStateFollowsBranch(t *testing.T) {
	log, _, err := Open(t.TempDir(), "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	log.SetVirtualLookup(func(provider, id string) bool { return provider == "local" && id == "auto" })
	if err := log.SaveModel("local", "auto", "off"); err != nil {
		t.Fatal(err)
	}
	if err := log.SaveVirtualState("local", "auto", json.RawMessage("1")); err != nil {
		t.Fatal(err)
	}
	parent := *log.Leaf()
	for _, state := range []string{"2", "null"} {
		if err := log.SaveVirtualState("local", "auto", json.RawMessage(state)); err != nil {
			t.Fatal(err)
		}
		if got := string(log.VirtualState("local", "auto")); got != state {
			t.Fatalf("state=%q", got)
		}
	}
	if _, err := log.Navigate(parent); err != nil {
		t.Fatal(err)
	}
	if err := log.SaveVirtualState("other", "auto", json.RawMessage("3")); err != nil {
		t.Fatal(err)
	}
	if got := string(log.VirtualState("local", "auto")); got != "1" {
		t.Fatalf("state after navigation=%q", got)
	}
	for _, msg := range []agent.Message{
		{Role: "assistant", Provider: "local", Model: "physical", API: "openai-completions"},
		{Role: "assistant", Provider: "local", Model: "auto", API: catalog.VirtualAPI, StopReason: "error"},
	} {
		if err := log.Append(msg); err != nil {
			t.Fatal(err)
		}
	}
	if log.Selection().ID != "auto" {
		t.Fatal("lost virtual selection")
	}
	log.SetVirtualLookup(nil)
	if log.Selection().ID != "physical" {
		t.Fatal("failed route hid physical fallback")
	}
	log.SetVirtualLookup(func(_, id string) bool { return id == "auto" })
	if err := log.SaveModel("local", "physical", "off"); err != nil {
		t.Fatal(err)
	}
	if log.Selection().ID != "physical" {
		t.Fatal("explicit model change ignored")
	}
}
