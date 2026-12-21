package llm

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
)

const openAIBase = "https://api.openai.com/v1"

// ResponseSession enables server-side storage explicitly. It is separate from
// CodexSession, whose socket continuation never opts into HTTP storage.
type ResponseSession struct {
	Background bool
	mu         sync.Mutex
	key        [sha256.Size]byte
	previous   continuation
}

func (c Client) storedResponses() bool {
	return c.Responses != nil && c.Provider == "openai" && c.API == "openai-responses" &&
		strings.TrimRight(c.BaseURL, "/") == openAIBase
}

func (c Client) cacheHints(body object, base string) {
	if !c.PromptCaching {
		return
	}
	switch {
	case c.Provider == "anthropic" && c.API == "anthropic-messages" && (base == "https://api.anthropic.com" || base == "https://api.anthropic.com/v1"):
		body["cache_control"] = object{"type": "ephemeral"}
	case c.Provider == "openai" && base == openAIBase && (c.API == "openai-responses" || c.API == "openai-completions"):
		key := sha256.Sum256([]byte(c.Model + "\x00" + c.System))
		body["prompt_cache_key"] = fmt.Sprintf("pi-%x", key[:16])
	}
}

func (c Client) stored(
	ctx context.Context,
	history []agent.Message,
	path string,
	full []byte,
	delta func(string),
	m *agent.Message,
) ([]agent.Block, error) {
	req, err := parseCodexRequest(full)
	if err != nil {
		return nil, err
	}
	delete(req.body, "type")
	session := c.Responses
	scope, err := json.Marshal([]any{path, c.SessionID, c.Key, c.Headers})
	if err != nil {
		return nil, err
	}
	key := sha256.Sum256(scope)
	session.mu.Lock()
	var previous continuation
	if key == session.key {
		previous = session.previous
	}
	session.mu.Unlock()
	data, err := req.frame(previous)
	if err != nil {
		return nil, err
	}
	body, err := c.send(ctx, history, path, data)
	var status *statusError
	if req.body["previous_response_id"] != nil && errors.As(err, &status) &&
		(status.status == 400 || status.status == 404) &&
		(strings.Contains(status.message, "previous_response_not_found") || strings.Contains(status.message, "previous_response_id")) {
		body, err = c.send(ctx, history, path, full)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	if session.Background && !c.DisableRetry {
		body = &backgroundStream{ReadCloser: body, ctx: ctx, client: c, path: path, history: history}
	}
	blocks, err := responsesStream(body, delta, m, c.updates)
	if err != nil {
		return nil, &interruptedResponseError{transport: "stored response", cause: err}
	}
	answer := *m
	answer.Content = blocks
	next := c.remember(req, answer)
	session.mu.Lock()
	session.key, session.previous = key, next
	session.mu.Unlock()
	return blocks, nil
}
