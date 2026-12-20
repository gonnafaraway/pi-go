package llm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type socketFrame struct {
	Type     string            `json:"type"`
	Input    []json.RawMessage `json:"input"`
	Previous string            `json:"previous_response_id"`
}

func socketClient(t *testing.T, handler http.HandlerFunc) Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	socket := new(CodexSession)
	t.Cleanup(socket.Close)
	claim := base64.RawURLEncoding.EncodeToString(
		[]byte(`{"https://api.openai.com/auth":{"chatgpt_account_id":"example"}}`),
	)
	client := srv.Client()
	client.Timeout = 3 * time.Second
	return Client{
		Provider: "openai-codex", API: codexAPI, BaseURL: srv.URL, Model: "demo", HTTP: client,
		Key: "test." + claim + ".fixture", SessionID: "sid", Socket: socket, Transport: "auto", DisableRetry: true,
	}
}

func acceptSocket(t *testing.T, w http.ResponseWriter, r *http.Request) *websocket.Conn {
	t.Helper()
	if r.URL.Path != "/codex/responses" || r.Header.Get("OpenAI-Beta") != "responses_websockets=2026-02-06" ||
		r.Header.Get(
			"session-id",
		) != r.Header.Get(
			"x-client-request-id",
		) || r.Header.Get("chatgpt-account-id") != "example" ||
		!strings.HasPrefix(
			r.Header.Get("Authorization"),
			"Bearer test.",
		) || r.Header.Get("Content-Type") != "" || r.Header.Get("Accept") != "" {
		t.Error("wrong websocket headers or path")
	}
	var upgrade websocket.Upgrader
	conn, err := upgrade.Upgrade(w, r, nil)
	if err != nil {
		t.Error(err)
		return nil
	}
	return conn
}

func sendSocketReply(conn *websocket.Conn, id string) error {
	if err := conn.WriteJSON(
		object{"type": "response.output_text.delta", "output_index": 0, "delta": "да"},
	); err != nil {
		return err
	}
	return conn.WriteJSON(
		object{
			"type":     "response.done",
			"response": object{"id": id, "status": "completed", "usage": object{"input_tokens": 3, "output_tokens": 2}},
		},
	)
}

func TestCodexSocketContinuationAndFullReplay(t *testing.T) {
	var count, dials atomic.Int32
	client := socketClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !websocket.IsWebSocketUpgrade(r) {
			t.Error("unexpected fallback")
			w.WriteHeader(400)
			return
		}
		conn := acceptSocket(t, w, r)
		if conn == nil {
			return
		}
		defer func() { _ = conn.Close() }()
		dials.Add(1)
		for {
			var frame socketFrame
			if err := conn.ReadJSON(&frame); err != nil {
				return
			}
			n := count.Add(1)
			if frame.Type != "response.create" {
				t.Error(frame.Type)
			}
			switch n {
			case 1:
				if len(frame.Input) != 1 || frame.Previous != "" {
					t.Error("first", frame)
				}
			case 2:
				if len(frame.Input) != 1 || frame.Previous != "r1" ||
					!strings.Contains(string(frame.Input[0]), "next") {
					t.Error("delta", frame)
				}
				_ = conn.WriteJSON(object{"type": "error", "error": object{"code": "previous_response_not_found"}})
				return
			case 3:
				if list := frame.Input; len(list) != 3 || frame.Previous != "" {
					t.Error("missing replay", frame)
				}
			case 4:
				if len(frame.Input) != 5 || frame.Previous != "" {
					t.Error("changed prefix continued", frame)
				}
			case 5:
				if len(frame.Input) != 7 || frame.Previous != "" {
					t.Error("fresh session continued", frame)
				}
			default:
				t.Error("extra frame", n)
				return
			}
			if err := sendSocketReply(conn, fmt.Sprintf("r%d", n)); err != nil {
				t.Error(err)
				return
			}
		}
	})
	var history []agent.Message
	for i, prompt := range []string{"hello", "next", "edit", "other"} {
		if i == 2 {
			history[0].Content = agent.Text("corrected")
		}
		if i == 3 {
			client.SessionID = "new-session"
		}
		history = append(history, agent.Message{Role: "user", Content: agent.Text(prompt)})
		var delta strings.Builder
		m, err := client.Complete(t.Context(), history, nil, func(text string) { delta.WriteString(text) })
		if err != nil || delta.String() != "да" || m.Usage == nil || m.Usage.TotalTokens != 5 {
			t.Fatal(i, m, err, delta.String())
		}
		history = append(history, m)
	}
	if count.Load() != 5 || dials.Load() != 3 {
		t.Fatal(count.Load(), dials.Load())
	}
}

func TestCodexSocketFallbackAndExplicitSSE(t *testing.T) {
	var upgrades, posts atomic.Int32
	c := socketClient(t, func(w http.ResponseWriter, r *http.Request) {
		if websocket.IsWebSocketUpgrade(r) {
			upgrades.Add(1)
			w.WriteHeader(426)
			return
		}
		if r.Method != "POST" || r.Header.Get("OpenAI-Beta") != "responses=experimental" {
			t.Error("invalid fallback")
		}
		posts.Add(1)
		_, _ = io.WriteString(
			w,
			"data: "+`{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}}`+"\n\n",
		)
	})
	for i := range 4 {
		if i == 2 {
			c.SessionID = "two"
		}
		if i == 3 {
			c.Transport = "sse"
			c.SessionID = "three"
		}
		m, err := c.Complete(t.Context(), nil, nil, nil)
		if err != nil || len(m.Content) == 0 || m.Content[0].Text != "ok" {
			t.Fatal(m, err)
		}
	}
	if upgrades.Load() != 2 || posts.Load() != 4 {
		t.Fatal(upgrades.Load(), posts.Load())
	}
}

func TestCodexSocketNoRetryAfterFirstEvent(t *testing.T) {
	var calls atomic.Int32
	c := socketClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		conn := acceptSocket(t, w, r)
		if conn == nil {
			return
		}
		defer func() { _ = conn.Close() }()
		if _, _, err := conn.ReadMessage(); err != nil {
			t.Error(err)
			return
		}
		_ = conn.WriteJSON(object{"type": "response.output_text.delta", "delta": "partial"})
	})
	var delta strings.Builder
	_, err := c.Complete(t.Context(), nil, nil, func(part string) { delta.WriteString(part) })
	var interrupted *interruptedResponseError
	if !errors.As(err, &interrupted) || delta.String() != "partial" || calls.Load() != 1 || transient(err) {
		t.Fatal(err, delta.String(), calls.Load())
	}
}

func TestCodexSocketCancelledRead(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	c := socketClient(t, func(w http.ResponseWriter, r *http.Request) {
		conn := acceptSocket(t, w, r)
		if conn == nil {
			return
		}
		defer func() { _ = conn.Close() }()
		if _, _, err := conn.ReadMessage(); err != nil {
			t.Error(err)
			return
		}
		cancel()
		_, _, _ = conn.ReadMessage()
	})
	_, err := c.Complete(ctx, nil, nil, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestCodexContinuationInvalidatesChangedTools(t *testing.T) {
	raw := []byte(`{"model":"demo","input":[{"role":"user","content":"start"}],"tools":[],"max_output_tokens":400}`)
	first, err := parseCodexRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	prev := continuation{response: "old", prefix: first.input, settings: first.settings}
	for _, tc := range []struct {
		tools     string
		continued bool
	}{{"[]", true}, {`[{"name":"new"}]`, false}} {
		current := fmt.Sprintf(
			`{"model":"demo","input":[{"role":"user","content":"start"},{"role":"user","content":"more"}],"tools":%s,"max_output_tokens":200}`,
			tc.tools,
		)
		request, err := parseCodexRequest([]byte(current))
		if err != nil {
			t.Fatal(err)
		}
		data, err := request.frame(prev)
		if err != nil {
			t.Fatal(err)
		}
		var frame socketFrame
		if err = json.Unmarshal(
			data,
			&frame,
		); err != nil || (frame.Previous != "") != tc.continued ||
			(len(frame.Input) == 1) != tc.continued {
			t.Error(string(data), err)
		}
	}
}

func TestCodexSocketConnectionLimit(t *testing.T) {
	var count atomic.Int32
	c := socketClient(t, func(w http.ResponseWriter, r *http.Request) {
		conn := acceptSocket(t, w, r)
		if conn == nil {
			return
		}
		defer func() { _ = conn.Close() }()
		if _, _, err := conn.ReadMessage(); err != nil {
			t.Error(err)
			return
		}
		if count.Add(1) == 1 {
			_ = conn.WriteJSON(object{"type": "error", "code": "websocket_connection_limit_reached"})
			return
		}
		_ = sendSocketReply(conn, "ok")
	})
	m, err := c.Complete(t.Context(), nil, nil, nil)
	if err != nil || m.ResponseID != "ok" || count.Load() != 2 {
		t.Fatal(err, m, count.Load())
	}
}
