package tui

import (
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestRestoreFlagsAndProviderBoundary(t *testing.T) {
	log := new(session.Log)
	control := new(pickerModels)
	start := catalog.Selection{Provider: "local", ID: "test/a", Thinking: "off"}
	if err := log.SaveModel("local", "test/b", "high"); err != nil {
		t.Fatal(err)
	}
	if got := chat.RestoreSelection(
		control,
		log.Selection(),
		start,
		true,
		true,
	); got != start ||
		control.selected != "" {
		t.Fatal(got)
	}
	if got := chat.RestoreSelection(
		control,
		log.Selection(),
		start,
		false,
		false,
	); got.ID != "test/b" || control.selected != "local/test/b" ||
		control.level != "high" {
		t.Fatal(got)
	}
	if err := log.SaveModel("remote", "outside", "off"); err != nil {
		t.Fatal(err)
	}
	control.selected = ""
	if got := chat.RestoreSelection(
		control,
		log.Selection(),
		start,
		false,
		false,
	); got != start ||
		control.selected != "" {
		t.Fatal(got)
	}
}
