package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
)

type fake struct {
	calls int
}

func (f *fake) Definitions() []agent.Tool { return []agent.Tool{{Name: "read"}} }
func (f *fake) Execute(context.Context, string, json.RawMessage) (string, error) {
	f.calls++
	return "file", nil
}

func TestScript(t *testing.T) {
	f := new(fake)
	s := New(f)
	journal, _, err := session.Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	s.SetJournal(journal)
	run := func(code string) (string, error) {
		a, _ := json.Marshal(map[string]string{"code": code})
		return s.Execute(t.Context(), "codemode", a)
	}
	out, err := run(`store("x",5);text(await tools.Read({path:"test"}));return typeof process`)
	if err != nil || !strings.Contains(out, "file\nundefined") {
		t.Fatal(out, err)
	}
	if _, err = run(`store("x",9); throw Error("bad")`); err == nil {
		t.Fatal("expected failure")
	}
	reloaded, err := session.Load(journal.Path)
	if err != nil {
		t.Fatal(err)
	}
	s.SetJournal(reloaded)
	out, err = run(`return load("x")`)
	if err != nil || !strings.HasSuffix(out, "5") {
		t.Fatal(out, err)
	}
	s.SetJournal(new(session.Log))
	if out, err = run(`return typeof load("x")`); err != nil || !strings.HasSuffix(out, "undefined") {
		t.Fatal(out, err)
	}
	s.SetJournal(reloaded)
	if _, err = run(`store("x",undefined)`); err != nil || string(reloaded.LoadCode()) != "{}" {
		t.Fatal(err, string(reloaded.LoadCode()))
	}
	if _, err = run(`return invoke("bash","{}") && tools.bash({})`); err == nil || f.calls != 1 {
		t.Fatal(err, f.calls)
	}
	if _, err = run("// @options: {\"timeout_ms\":100}\nwhile(true){}"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

type batchTools struct{ fake }

func (*batchTools) Parallel(name string) bool { return name == "read" }
func TestBatchDependencies(t *testing.T) {
	tools := new(batchTools)
	s := New(tools)
	got, err := s.Execute(
		t.Context(),
		"codemode",
		json.RawMessage(`{"code":"return await batch([{id:'b',name:'read',after:['a']},{id:'a',name:'read'}])"}`),
	)
	if err != nil || tools.calls != 2 || strings.Count(got, "file") != 2 {
		t.Fatal(got, tools.calls, err)
	}
	if _, err := s.batch(
		t.Context(),
		`[{"id":"a","name":"read"},{"id":"b","name":"write"}]`,
	); err == nil ||
		tools.calls != 2 {
		t.Fatal("unsafe batch dispatched")
	}
}
