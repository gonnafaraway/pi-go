package catalog

import (
	"encoding/json"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// VirtualAPI identifies a selection that must be resolved before every request.
const VirtualAPI = "pi-virtual"

type RouteContext struct {
	Model    Model          `json:"model"`
	Thinking string         `json:"thinkingLevel,omitempty"`
	Message  *agent.Message `json:"message,omitempty"`
}

type RouteRequest struct {
	Model    Model           `json:"model"`
	Thinking string          `json:"thinkingLevel"`
	Reason   string          `json:"reason"`
	Messages []any           `json:"messages"`
	State    json.RawMessage `json:"state,omitempty"`
	Previous *RouteContext   `json:"previous,omitempty"`
	Failed   *RouteContext   `json:"failed,omitempty"`
}

// Route intentionally accepts only a catalog identity. The physical provider
// owns the transport, endpoint, credentials and limits.
type Route struct {
	Model struct {
		Provider string `json:"provider"`
		ID       string `json:"id"`
	} `json:"model"`
	Thinking string          `json:"thinkingLevel"`
	State    json.RawMessage `json:"state"`
}
