package tui

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestWritePrefix(t *testing.T) {
	for input, want := range map[string]string{
		`{"content":"line\nreturn 42`: "line\nreturn 42",
		`{"content":"line\u26`:        "line",
		`{"content":"line\u2603 `:     "line☃ ",
		`{"content":"line\`:           "line",
		`{"content":"a\"b\\c`:         "a\"b\\c",
		`{"content":"\uD83D\uDC4B`:    "👋",
		"{\"content\":\"hi\xe7\x95":   "hi",
		`{"content":"abc","path":`:    "abc",
		`{"content":false}`:           "",
	} {
		got := previewWrite([]byte(input))
		if got.Content != want {
			t.Errorf("%q => %q, want %q", input, got.Content, want)
		}
	}
}

func TestWritePrefixAgainstPi(t *testing.T) {
	root := os.Getenv("PI_TEST_PI_NPM")
	if root == "" {
		t.Skip("set PI_TEST_PI_NPM to an isolated Pi installation")
	}
	inputs := []string{
		`{"path":"src/файл.go","content":"package main\n\nfunc main() {\n\tprintln(\"界\")\n}\n"}`,
		`{"content":" \t\u2603\uD83D\uDC4B \\ end ","file_path":"a.ts"}`,
		`{ "path" : "D:\\src\\file.py", "content" : "print('hello')\n" }`,
		`{"path":"demo.md","content":"☕️ **bold**\r\n\n最后一行"}`,
	}
	input, err := json.Marshal(inputs)
	if err != nil {
		t.Fatal(err)
	}
	runner := filepath.Join("..", "..", "..", "..", "benchmarks", "write-stream.mjs")
	cmd := exec.CommandContext(t.Context(), "node", runner, root)
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var want [][2]string
	if err = json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, input := range inputs {
		var raw []byte
		for _, char := range input {
			raw = append(raw, string(char)...)
			got := previewWrite(raw)
			if n >= len(want) {
				t.Fatal("missing frame", n)
			}
			if got.Path != want[n][0] || got.Content != want[n][1] {
				t.Fatalf("%q => (%q,%q), Pi %q", raw, got.Path, got.Content, want[n])
			}
			n++
		}
	}
	if n != len(want) {
		t.Fatal(n, len(want))
	}
	t.Logf("Pi and Go agreed on %d partial write previews", n)
}

func TestLiveWriteDisplay(t *testing.T) {
	s := queuedScreen(t)
	s.colors = palette{"syntaxKeyword": "#dd0000"}
	stream := terminalStream{send: func(m tea.Msg) { s.Update(m) }}
	defer stream.flush()
	m := agent.Message{Role: "assistant", Content: []agent.Block{
		{Type: "toolCall", ID: "one", Name: "write"},
		{Type: "toolCall", ID: "two", Name: "write"},
		{Type: "toolCall", ID: "other", Name: "other"},
	}}
	stream.emit(agent.Event{Type: "message_start", Message: &m})
	send := func(index int, delta string) {
		u := &agent.Update{Type: "toolcall_delta", ContentIndex: index, Partial: &m, Delta: delta}
		stream.emit(agent.Event{Type: "message_update", AssistantMessageEvent: u})
	}
	send(1, `{"file_path":"name.py","content":"def f():\n`)
	send(0, `{"path":"doc\n.go","content":"func init() {\n`)
	send(2, `{"content":"unrelated"}`)
	stream.flush()
	got := ansi.Strip(s.view.GetContent())
	if !strings.Contains(got, "doc .go\nfunc init()") || !strings.Contains(got, "name.py\ndef f()") ||
		strings.Index(got, "doc .go") > strings.Index(got, "name.py") || strings.Contains(got, "unrelated") ||
		!strings.Contains(s.stream.writeText, s.colors.style("syntaxKeyword").Render("func")) {
		t.Fatal(s.stream.writeText)
	}
	send(0, `\u001b]52;test\u0007`+strings.Repeat(`\nextra`, 13)+`"}`)
	send(1, strings.Repeat("x", maxWritePreview*2))
	stream.flush()
	if len(stream.writes[1]) > maxWritePreview || strings.Contains(s.stream.writeText, "\x1b]52;") ||
		!strings.Contains(s.stream.writeText, "more lines") ||
		s.transcript.Len() != 0 {
		t.Fatal("unsafe or unbounded preview")
	}
	stream.emit(agent.Event{Type: "message_end", Message: &m})
	if len(stream.writes) != 0 || s.stream.writeText != "" || strings.Contains(s.transcript.String(), "doc .go") ||
		len(m.Content[0].Arguments) != 0 {
		t.Fatal("partial data escaped preview")
	}
}
