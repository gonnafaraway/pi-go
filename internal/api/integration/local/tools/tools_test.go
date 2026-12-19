package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTools(t *testing.T) {
	t.Chdir(t.TempDir())
	set, err := New("read,write,edit,find,grep,ls,bash", "bash")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, input, want string
		fail              bool
	}{
		{"write", `{"path":"src/a.go","content":"one\r\ntwo\r\nthree\r\n"}`, "Wrote", false},
		{"read", `{"path":"src/a.go","offset":2,"limit":1}`, "two", false},
		{"edit", `{"path":"src/a.go","edits":[{"oldText":"three","newText":"four"},{"oldText":"one","newText":"two"}]}`, "Wrote", false},
		{"edit", `{"path":"src/a.go","oldText":"two","newText":"x"}`, "", true},
		{"edit", `{"path":"src/a.go","edits":[{"oldText":"four","newText":"x"},{"oldText":"our","newText":"y"}]}`, "", true},
		{"ls", `{}`, "src/", false},
		{"find", `{"pattern":"**/*.go"}`, "src/a.go", false},
		{"grep", `{"pattern":"FOUR","ignoreCase":true,"glob":"*.go"}`, "src/a.go:3: four", false},
		{"bash", `{"command":"echo forbidden"}`, "", true},
		{"write", `{"path":"src/a.go"}`, "", true},
	} {
		got, err := set.Execute(t.Context(), tt.name, json.RawMessage(tt.input))
		if (err != nil) != tt.fail || !strings.Contains(got, tt.want) {
			t.Errorf("%s %s: %q, %v", tt.name, tt.input, got, err)
		}
	}
	b, err := os.ReadFile(filepath.Join("src", "a.go"))
	if err != nil || string(b) != "two\r\ntwo\r\nfour\r\n" {
		t.Fatalf("unexpected file %q %v", b, err)
	}
}

func TestToolSelection(t *testing.T) {
	for _, tt := range []struct {
		names, exclude string
		size           int
	}{
		{"", "", 0}, {"read", "read", 0}, {"read,read,ls", "ls", 1}, {"read,bash,edit,write", "", 4},
	} {
		s, err := New(tt.names, tt.exclude)
		if err != nil || len(s.Definitions()) != tt.size {
			t.Errorf("%+v: %v", tt, err)
		}
	}
}
