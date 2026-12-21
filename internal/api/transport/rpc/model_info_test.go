package rpc

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestModelInfoHidesCredentialsAndUsageTotals(t *testing.T) {
	for _, raw := range []string{
		"https://user:secret@example.org", "https://example.org/v1?key=secret", "https://example.org/#secret", "file:///secret",
	} {
		model := catalog.Model{Type: "chat", BaseURL: raw, Headers: map[string]string{"X-Private": "secret"}}
		data, err := json.Marshal(describeModel(model))
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"secret", "baseUrl", "headers", "total", `"type"`} {
			if strings.Contains(string(data), key) {
				t.Fatalf("unexpected %s in %s", key, data)
			}
		}
		if model.BaseURL != raw || model.Headers["X-Private"] != "secret" {
			t.Fatal("catalog was mutated")
		}
	}
}

func TestOptionalReplyFields(t *testing.T) {
	s := &server{chat: chat.New(nil, nil, nil, nil)}
	for requestType, key := range map[string]string{"get_state": "sessionName", "get_last_assistant_text": "text"} {
		response, err := s.handle(t.Context(), request{Type: requestType})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := response.(object)[key]; ok {
			t.Fatalf("unexpected %s in %v", key, response)
		}
	}
}
