package tui

import (
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/transport/rpc"
)

func TestRestoreFlagsAndProviderBoundary(t *testing.T) {
	log := new(session.Log)
	control := new(pickerModels)
	start := env.Selection{Provider: "local", ID: "test/a", Thinking: "off"}
	if err := log.SaveModel("local", "test/b", "high"); err != nil {
		t.Fatal(err)
	}
	if got := rpc.RestoreSelection(control, log, start, true, true); got != start || control.selected != "" {
		t.Fatal(got)
	}
	if got := rpc.RestoreSelection(
		control,
		log,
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
	if got := rpc.RestoreSelection(control, log, start, false, false); got != start || control.selected != "" {
		t.Fatal(got)
	}
}
