package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
)

func TestPromptRoundTrip(t *testing.T) {
	tools := []agent.Tool{{Name: "read", Description: "Read files"}}
	p := buildPrompt(env.Options{Append: "extra"}, tools, "/work", "project", "skills", "")
	p.Model = modelSection(catalog.Model{Provider: "local", Name: "Coder", ID: "test"})
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var state agent.SystemState
	state.Apply(&agent.Message{Role: "system", SystemFields: &agent.SystemFields{Sections: raw}})
	if state.Prompt() != p.Text() ||
		!strings.Contains(
			p.Text(),
			"<model>\nYou are powered by the model Coder (id: test, provider: local).\n</model>",
		) ||
		p.Skills == "" ||
		p.ProjectContext == "" {
		t.Fatal(p.Text())
	}
}

func TestCustomPromptAndModelSwitch(t *testing.T) {
	p := buildPrompt(env.Options{System: "Custom", Append: "extra"}, nil, "/work", "", "hidden", "")
	if p.Tools != "" || p.Rules != "" || p.Docs != "" || p.Skills != "" || p.Preamble != "Custom" ||
		p.Addendum != "<addendum>\nextra\n</addendum>" {
		t.Fatal(p.Text())
	}
	client := &llm.Client{Provider: "local", Model: "first"}
	c := newController(client)
	c.setPrompt(p, c.CurrentModel())
	if _, err := c.Select("local", "second"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(client.System, "first") || !strings.Contains(client.System, "second") ||
		client.System != client.Instructions.Text() {
		t.Fatal(client.System)
	}
}
