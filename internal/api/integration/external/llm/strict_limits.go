package llm

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/bedrock"
)

func (c Client) claudeTools() bool {
	return c.API == "anthropic-messages" || c.API == bedrock.API && c.Bedrock.ToolChoice != "none"
}

// Both Claude endpoints can reject a set of valid schemas when their
// combined grammar is too large. Only HTTP rejections before streaming
// qualify. A similarly worded model response must never be replayed.
func (c Client) strictLimitResponse(resp *http.Response, data []byte) bool {
	if !c.claudeTools() || resp.StatusCode != http.StatusBadRequest {
		return false
	}
	var detail struct {
		Type    string `json:"__type"`
		Message string `json:"message"`
		Error   struct{ Type, Message string }
	}
	if json.Unmarshal(data, &detail) != nil {
		return false
	}
	message := detail.Message
	if c.API == bedrock.API {
		kind := resp.Header.Get("X-Amzn-Errortype")
		if kind == "" {
			kind = detail.Type
		}
		kind, _, _ = strings.Cut(kind, ":")
		if i := strings.LastIndexByte(kind, '#'); i >= 0 {
			kind = kind[i+1:]
		}
		if kind != "ValidationException" {
			return false
		}
	} else {
		if detail.Error.Type != "invalid_request_error" {
			return false
		}
		message = detail.Error.Message
	}
	return strings.Contains(message, "The compiled grammar is too large") ||
		strings.Contains(message, "Too many strict tools (") ||
		strings.Contains(message, "Schemas contains too many parameters with union types (")
}

func prefersStrict(tool agent.Tool) bool {
	if len(tool.ConstrainedSampling) == 0 {
		return false
	}
	var cfg struct{ Type, Strict string }
	return json.Unmarshal(tool.ConstrainedSampling, &cfg) == nil && cfg.Type == "json_schema" && cfg.Strict == "prefer"
}

func (c Client) retryStrictLimit(err error, tools []agent.Tool, meta catalog.Model) bool {
	var status *statusError
	if !errors.As(err, &status) || !status.strictLimit || !c.supportsStrictTools(meta) {
		return false
	}
	var reject func(string, any) bool
	if c.API == "anthropic-messages" {
		reject = anthropicUnsupported
	}
	for _, tool := range tools {
		if prefersStrict(tool) {
			if _, strict, _ := toolParameters(tool, true, reject); strict {
				return true
			}
		}
	}
	return false
}

func withoutPreferredSampling(tools []agent.Tool) []agent.Tool {
	copyTools := slices.Clone(tools)
	for i, t := range copyTools {
		if prefersStrict(t) {
			copyTools[i].ConstrainedSampling = nil
		}
	}
	return copyTools
}

func (r *RetryControl) overStrictLimit(id string) bool {
	if r == nil || id == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.strictLimits[id]
}

func (r *RetryControl) markStrictLimit(id string) {
	if r == nil || id == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.strictLimits == nil {
		r.strictLimits = make(map[string]bool)
	}
	if len(r.strictLimits) >= 10000 {
		for key := range r.strictLimits {
			delete(r.strictLimits, key)
			break
		}
	}
	r.strictLimits[id] = true
}
