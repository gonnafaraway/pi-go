package coding

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/service/inference"
)

func TestWorkspaceSharesOnlyItsOwnSocket(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	t.Setenv("PI_PROVIDER", "openai-codex")
	t.Setenv("PI_MODEL", "gpt-6.2-sol")
	claim := base64.RawURLEncoding.EncodeToString(
		[]byte(`{"https://api.openai.com/auth":{"chatgpt_account_id":"example"}}`),
	)
	key := "test." + claim + ".fixture"
	t.Setenv("PI_CODEX_ACCESS_TOKEN", key)
	var dials atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var upgrade websocket.Upgrader
		conn, err := upgrade.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		dials.Add(1)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
			if err := conn.WriteMessage(
				websocket.TextMessage,
				[]byte(`{"type":"response.output_text.delta","output_index":0,"delta":"ok"}`),
			); err != nil {
				return
			}
			if err := conn.WriteMessage(
				websocket.TextMessage,
				[]byte(`{"type":"response.done","response":{"id":"r","status":"completed"}}`),
			); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	f := Factory{NewClient: func(o config.InferenceSettings) *llm.Client {
		o.BaseURL = server.URL
		o.Key = key
		o.Token = nil
		o.Transport = "auto"
		return inference.NewClient(o)
	}}
	w, err := f.OpenWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	for i, want := range []int32{1, 1, 2, 3} {
		if i == 2 {
			if err := w.Reset(); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Prompt(ctx, "hi", "", i == 3, func(agent.Event) {}); err != nil {
			t.Fatal(err)
		}
		if dials.Load() != want {
			t.Fatalf("step %d: %d connections, want %d", i, dials.Load(), want)
		}
	}
}
