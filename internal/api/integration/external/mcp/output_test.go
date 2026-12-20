package mcp

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestOutputStorage(t *testing.T) {
	ext := extensionOf("https://example.test/../../sample.tar.gz?name=.jpg")
	if ext != ".gz" || extensionOf("test://server/foo.bad-suffix") != ".bin" ||
		extensionOf("../../path.123456789") != ".bin" {
		t.Fatal(ext)
	}
	data := []byte{0xff, 0, 0x80}
	path, err := saveOutput(data, ext)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(path) }()
	info, err := os.Stat(path)
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 || filepath.Ext(path) != ".gz" {
		t.Fatal(info, err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal(got, err)
	}
}

func TestOutputLimit(t *testing.T) {
	fail := func([]byte, string) (string, error) { return "", errors.New("disk full") }
	exact := strings.Repeat("x", outputLimit)
	if blocks := limitOutput(agent.Text(exact), fail); len(blocks) != 1 || blocks[0].Text != exact {
		t.Fatal("truncated at the exact limit")
	}
	input := strings.Repeat("🚀日", 3200) + "\n"
	blocks := limitOutput([]agent.Block{
		{Type: "image", Data: "first"}, {Type: "text", Text: input}, {Type: "image", Data: "second"},
	}, fail)
	if len(blocks) != 3 || blocks[1].Data != "first" || blocks[2].Data != "second" ||
		!utf8.ValidString(blocks[0].Text) || !strings.Contains(blocks[0].Text, "Total output lines: 1") ||
		!strings.Contains(blocks[0].Text, "Could not save the full output: disk full") {
		t.Fatal("invalid fallback for unsaved output")
	}
	if got := resourceText(
		part{URI: "demo://1"},
		[]byte{1, 2},
		fail,
	); got != "[Binary resource demo://1 (unknown type, 2B) could not be saved: disk full]" {
		t.Fatal(got)
	}
}

func TestResourceContents(t *testing.T) {
	got, err := resourceBlocks(
		"docs",
		"demo://dir",
		[]part{{URI: "file:///a", Text: "A"}, {URI: "file:///b", Text: "B"}},
	)
	if err != nil || textParts(got) != "file:///a:\nA\nfile:///b:\nB" {
		t.Fatal(got, err)
	}
	got, err = resourceBlocks("docs", "demo://empty", nil)
	if err != nil || textParts(got) != "Resource demo://empty is empty." {
		t.Fatal(got, err)
	}
}

func TestModelContentAgainstPi(t *testing.T) {
	root := os.Getenv("PI_TEST_PI_SOURCE")
	if root == "" {
		t.Skip("set PI_TEST_PI_SOURCE to the upstream checkout")
	}
	blob := func(uri, mime string, data []byte) object {
		return object{
			"type":     "resource",
			"resource": object{"uri": uri, "mimeType": mime, "blob": base64.StdEncoding.EncodeToString(data)},
		}
	}
	text := func(s string) object { return object{"type": "text", "text": s} }
	image := object{"type": "image", "data": sampleImage, "mimeType": "image/png"}
	cases := [][]object{
		{{"type": "audio", "mimeType": "audio/ogg", "data": "AA=="}, {"type": "future"}},
		{
			{
				"type":        "resource_link",
				"name":        "readme",
				"title":       "Read me",
				"uri":         "test://ref",
				"size":        1536,
				"mimeType":    "text/plain",
				"description": "project docs",
			},
		},
		{
			blob("test://doc/d.json", "application/problem+json; charset=UTF-8", []byte(`{"x":true}`)),
			blob("test://doc/text", "text/plain", []byte("Привет")),
		},
		{blob("test://doc/in.pdf?value=x", "application/pdf", []byte{0, 255, 1}), blob("test://ref", "", []byte{2, 3})},
		{text(strings.Repeat("a", outputLimit))},
		{image, text(strings.Repeat("🚀日", 1800)), text(strings.Repeat("文", 4000) + "\n"), image},
		{text(strings.Repeat("x\n", 11000))},
	}
	raw, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	runner := filepath.Join("..", "..", "..", "..", "..", "benchmarks", "mcp-output.mjs")
	cmd := exec.CommandContext(t.Context(), "node", "--experimental-strip-types", runner, root)
	cmd.Stdin = bytes.NewReader(raw)
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		Content []agent.Block
		Saved   map[string][]byte
	}
	var expected []result
	if err := json.Unmarshal(data, &expected); err != nil || len(expected) != len(cases) {
		t.Fatal(err)
	}
	var parts [][]part
	if err := json.Unmarshal(raw, &parts); err != nil {
		t.Fatal(err)
	}
	for i, input := range parts {
		got := result{Saved: map[string][]byte{}}
		got.Content, err = decodeParts("docs", input, func(data []byte, ext string) (string, error) {
			got.Saved[ext] = data
			return "fixture" + ext, nil
		})
		if err != nil || !reflect.DeepEqual(got, expected[i]) {
			t.Errorf(
				"MCP conversion case %d differs from Pi: %v, got %.220s, want %.220s",
				i,
				err,
				textParts(got.Content),
				textParts(expected[i].Content),
			)
		}
	}
}
