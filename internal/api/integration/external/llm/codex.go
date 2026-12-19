package llm

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

const codexAPI = "openai-codex-responses"

func (c Client) codex(history []agent.Message, tools []agent.Tool, meta catalog.Model) (string, object) {
	_, body := c.responses(history, tools)
	delete(body, "instructions")
	if c.System != "" {
		developer := object{"role": "developer", "content": []object{{"type": "input_text", "text": c.System}}}
		body["input"] = append([]object{developer}, body["input"].([]object)...)
	}
	body["text"] = object{"verbosity": "low"}
	body["include"] = []string{"reasoning.encrypted_content"}
	body["tool_choice"] = "auto"
	body["parallel_tool_calls"] = true
	if c.SessionID != "" {
		body["prompt_cache_key"] = c.SessionID
	}
	if c.Thinking != "" && c.Thinking != "off" {
		level := c.Thinking
		if mapped := meta.ThinkingLevelMap[level]; mapped != nil {
			level = *mapped
		}
		body["reasoning"] = object{"effort": level, "summary": "auto"}
	} else if meta.Reasoning {
		if off, exists := meta.ThinkingLevelMap["off"]; !exists {
			body["reasoning"] = object{"effort": "none"}
		} else if off != nil {
			body["reasoning"] = object{"effort": *off}
		}
	}
	base := strings.TrimRight(c.BaseURL, "/")
	switch {
	case strings.HasSuffix(base, "/codex/responses"):
		return "", body
	case strings.HasSuffix(base, "/codex"):
		return "/responses", body
	default:
		return "/codex/responses", body
	}
}

// The account claim is a routing hint. Authentication remains the server's job.
func (c Client) codexHeaders(req *http.Request) error {
	parts := strings.Split(c.Key, ".")
	if len(parts) != 3 {
		return errors.New("expected a Codex OAuth access token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	var claims struct {
		Auth struct {
			AccountID string `json:"chatgpt_account_id"`
		} `json:"https://api.openai.com/auth"`
	}
	if err != nil || json.Unmarshal(payload, &claims) != nil || strings.TrimSpace(claims.Auth.AccountID) == "" {
		return errors.New("missing Codex account ID in OAuth access token")
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("chatgpt-account-id", claims.Auth.AccountID)
	req.Header.Set("OpenAI-Beta", "responses=experimental")
	req.Header.Set("Accept", "text/event-stream")
	if req.Header.Get("originator") == "" {
		req.Header.Set("originator", "pi")
	}
	if c.SessionID != "" {
		req.Header.Set("session-id", c.SessionID)
		req.Header.Set("x-client-request-id", c.SessionID)
	}
	return nil
}
