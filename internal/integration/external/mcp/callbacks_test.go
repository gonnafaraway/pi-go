package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestIncomingHandlerErrorsStayLocal(t *testing.T) {
	p := server{callbacks: callbacks{requests: map[string]RequestHandler{
		"broken": func(context.Context, json.RawMessage) (json.RawMessage, error) {
			return nil, errors.New("private output")
		},
		"invalid": func(context.Context, json.RawMessage) (json.RawMessage, error) { return json.RawMessage("{"), nil },
		"empty":   func(context.Context, json.RawMessage) (json.RawMessage, error) { return nil, nil },
	}}}
	for method, want := range map[string]string{"broken": "-32603", "invalid": "-32603", "missing": "-32601", "empty": `"result":{}`} {
		answer, err := json.Marshal(p.answer(t.Context(), response{ID: json.RawMessage("12"), Method: method}))
		if err != nil || !strings.Contains(string(answer), want) || strings.Contains(string(answer), "private") {
			t.Error(method, err, string(answer))
		}
	}
}
