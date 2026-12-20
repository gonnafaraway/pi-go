package session

import (
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestBranchSelection(t *testing.T) {
	log, _, err := Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = log.SaveModel("local", "one", "high"); err != nil {
		t.Fatal(err)
	}
	first := *log.Leaf()
	if err = log.SaveModel("local", "one", "high"); err != nil || first != *log.Leaf() {
		t.Fatal("duplicate selection", err)
	}
	if err = log.SaveModel("local", "two", "off"); err != nil {
		t.Fatal(err)
	}
	second := *log.Leaf()
	if _, err = log.Navigate(first); err != nil {
		t.Fatal(err)
	}
	if err = log.Append(
		agent.Message{Role: "assistant", Provider: "local", Model: "three", Content: agent.Text("answer")},
	); err != nil {
		t.Fatal(err)
	}
	log, err = Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	if got := log.Selection(); got.Provider != "local" || got.ID != "three" || got.Thinking != "high" {
		t.Fatal(got)
	}
	if _, err = log.Navigate(second); err != nil {
		t.Fatal(err)
	}
	if got := log.Selection(); got.Provider != "local" || got.ID != "two" || got.Thinking != "off" {
		t.Fatal(got)
	}
}
