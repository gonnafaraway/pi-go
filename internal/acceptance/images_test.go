package acceptance_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/app"
)

func TestBlockedImagesStayInJournalAndOutOfRequests(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	settings := []byte(`{"images":{"autoResize":false,"blockImages":true},"terminal":{"showImages":true}}`)
	if err := os.WriteFile("settings.json", settings, 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 2050, 4))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("example.png", buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	encoded := []byte(base64.StdEncoding.EncodeToString(buf.Bytes()))
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		n := calls.Add(1)
		want := min(2, int(n))
		if bytes.Contains(body, encoded) || bytes.Contains(body, []byte("data:image/")) ||
			bytes.Count(body, []byte("Image reading is disabled.")) != want {
			t.Errorf("request %d contains image data or incorrect placeholders: %s", n, body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 1 {
			_, _ = fmt.Fprintln(
				w,
				`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"read","arguments":"{\"path\":\"example.png\"}"}}]}}]}`,
			)
		} else {
			_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"done"}}]}`)
		}
		_, _ = fmt.Fprintln(w, "data: [DONE]")
	}))
	defer server.Close()
	path := filepath.Join(dir, "images.jsonl")
	input, err := os.CreateTemp(dir, "input")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = input.Close() }()
	args := []string{
		"--agent-dir", dir, "--no-mcp", "--no-extensions", "--no-approve", "--provider", "openai",
		"--base-url", server.URL + "/v1", "--api-key", "fixture", "--session", path, "-p",
	}
	for _, prompt := range [][]string{{"check", "@example.png", "@example.png"}, {"again"}} {
		var stderr bytes.Buffer
		if err := app.Run(t.Context(), append(args, prompt...), input, io.Discard, &stderr); err != nil {
			t.Fatal(err, stderr.String())
		}
	}
	log, err := os.ReadFile(path)
	if err != nil || calls.Load() != 3 || bytes.Count(log, encoded) != 3 {
		t.Fatal(err, calls.Load(), bytes.Count(log, encoded))
	}
}
