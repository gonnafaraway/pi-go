package roam

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
)

type message struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

func (s *Server) history(w http.ResponseWriter, _ *http.Request) {
	messages := []message{}
	for _, m := range s.workspace.History() {
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		var text strings.Builder
		for _, block := range m.Content {
			if block.Type == "text" {
				text.WriteString(block.Text)
			}
		}
		if text.Len() > 0 {
			messages = append(messages, message{Role: m.Role, Text: text.String()})
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"directory": s.directory, "messages": messages})
}

func (s *Server) reset(w http.ResponseWriter, _ *http.Request) {
	if err := s.workspace.Reset(); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type update struct {
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`
}

func (s *Server) prompt(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Prompt, Model string
		Tools         bool
	}
	if !readJSON(w, r, &req) || strings.TrimSpace(req.Prompt) == "" || len(req.Model) > 512 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	w.Header().Set("Content-Type", "application/x-ndjson")
	encode := json.NewEncoder(w)
	controller := http.NewResponseController(w)
	send := func(kind, text string) {
		if ctx.Err() != nil {
			return
		}
		if encode.Encode(update{Kind: kind, Text: text}) != nil || controller.Flush() != nil {
			cancel()
		}
	}
	send("start", "")
	err := s.workspace.Prompt(ctx, req.Prompt, strings.TrimSpace(req.Model), req.Tools, func(e agent.Event) {
		switch e.Type {
		case "message_update":
			if e.Delta != "" {
				send("text", e.Delta)
			}
		case "tool_execution_start":
			send("tool", e.ToolName)
		}
	})
	if err != nil {
		send("error", "Request failed. Check your model and sign-in with pi auth check, then try again.")
		return
	}
	send("done", "")
}
