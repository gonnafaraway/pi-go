// Package llm translates Pi messages to provider HTTP protocols.
package llm

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/integration/external/azure"
	"github.com/gonnafaraway/pi-go/internal/integration/external/bedrock"
)

type Client struct {
	Responses                             *ResponseSession
	PromptCaching                         bool
	ThinkingBudgets                       catalog.ThinkingBudgets
	HTTPIdleTimeout                       time.Duration
	WebSocketConnectTimeout               *time.Duration
	Instructions                          agent.PromptSections
	Socket                                *CodexSession
	Transport                             string
	Lookup                                func(string, string) (catalog.Model, bool)
	Interactions                          InteractionsOptions
	Bedrock                               bedrock.Options
	Mistral                               MistralOptions
	SessionID                             string
	Azure                                 azure.Options
	PiOptions                             PiMessagesOptions
	Policy                                *RetryPolicy
	updates                               *updates
	Token                                 func(context.Context) (string, error)
	Headers                               map[string]string
	Retry                                 *RetryControl
	DisableRetry                          bool
	API, Thinking                         string
	HTTP                                  *http.Client
	BaseURL, Key, Provider, Model, System string
}

func (c Client) metadata() (catalog.Model, bool) {
	if c.Lookup != nil {
		return c.Lookup(c.Provider, c.Model)
	}
	return catalog.Lookup(c.Provider, c.Model)
}

// SetSessionID updates the routing key when the active journal changes.
func (c *Client) SetSessionID(id string) { c.SessionID = id }

func (c Client) ModelIdentity() (string, string, string) { return c.Provider, c.Model, c.Thinking }

func (c Client) MaxOutputTokens() int {
	meta, _ := c.metadata()
	return meta.MaxTokens
}

func (c Client) ContextSize() int {
	meta, _ := c.metadata()
	return meta.ContextWindow
}

type object = map[string]any

func (c Client) complete(
	ctx context.Context,
	history []agent.Message,
	tools []agent.Tool,
	delta func(string),
) (agent.Message, error) {
	if c.API == catalog.VirtualAPI {
		return agent.Message{}, errors.New("virtual model must be routed before streaming")
	}
	if c.HTTP == nil {
		return agent.Message{}, errors.New("missing HTTP client")
	}
	meta, known := c.metadata()
	c.API = c.chatAPI(meta)
	if c.updates != nil {
		c.updates.partial.API = c.API
	}
	if known && (c.API != mistralAPI || slices.Contains(meta.Input, "image")) {
		var err error
		history, err = fitHistory(history, meta)
		if err != nil {
			return agent.Message{}, err
		}
	}
	if c.claudeTools() && c.Retry.overStrictLimit(c.SessionID) {
		tools = withoutPreferredSampling(tools)
	}
	path, data, err := c.payload(history, tools, meta)
	if err != nil {
		return agent.Message{}, err
	}
	if err := c.resolveCredentials(ctx); err != nil {
		return agent.Message{}, err
	}
	m := agent.Message{Role: "assistant", Model: c.Model, Provider: c.Provider, API: c.API}
	handled := false
	if c.API == codexAPI {
		handled, err = c.trySocket(ctx, path, data, delta, &m, meta)
	}
	if c.storedResponses() {
		m.Content, err = c.stored(ctx, history, path, data, delta, &m)
		handled = true
	}
	if !handled {
		body, sendErr := c.send(ctx, history, path, data)
		if sendErr != nil && !c.DisableRetry && ctx.Err() == nil && c.retryStrictLimit(sendErr, tools, meta) {
			c.Retry.markStrictLimit(c.SessionID)
			path, data, err = c.payload(history, withoutPreferredSampling(tools), meta)
			if err != nil {
				return agent.Message{}, err
			}
			body, sendErr = c.send(ctx, history, path, data)
		}
		if sendErr != nil {
			return agent.Message{}, sendErr
		}
		defer func() { _ = body.Close() }()
		m.Content, err = c.decode(body, delta, &m, meta)
	}
	if known && m.Usage != nil && m.Usage.Cost == nil {
		cost := meta.Estimate(*m.Usage)
		m.Usage.Cost = &cost
	}
	if err == nil && c.updates != nil {
		c.updates.finish(m)
	}
	return m, err
}

func (c Client) chatAPI(meta catalog.Model) string {
	if c.API != "" {
		return c.API
	}
	switch c.Provider {
	case "radius":
		return piMessagesAPI
	case "anthropic":
		return "anthropic-messages"
	case "google-ai-ultra":
		return interactionsAPI
	case "openai-codex":
		return codexAPI
	case "google-vertex":
		return vertexAPI
	case "google":
		return "google-generative-ai"
	case "amazon-bedrock":
		return bedrock.API
	case "mistral":
		return mistralAPI
	case "azure":
		if meta.API != "" {
			return meta.API
		}
		return azure.Responses
	default:
		return "openai-completions"
	}
}

func (c Client) usesAzure() bool {
	return c.API == azure.Responses || c.Provider == "azure" && c.API == "openai-completions"
}

// replaySystem collapses transcript instructions for transports with one
// system prompt. Only the live tool registry supplies executable tools.
func (c *Client) replaySystem(history []agent.Message) []agent.Message {
	first := slices.IndexFunc(history, func(m agent.Message) bool { return m.Role == "system" })
	if first < 0 {
		return history
	}
	var state agent.SystemState
	filtered := make([]agent.Message, 0, len(history)-1)
	filtered = append(filtered, history[:first]...)
	for i := first; i < len(history); i++ {
		if history[i].Role == "system" {
			// Request routing always uses live tools. Avoid decoding every
			// saved tool schema while rebuilding just the instruction text.
			msg := history[i]
			if msg.SystemFields != nil {
				msg.SystemFields = &agent.SystemFields{Sections: msg.Sections}
			}
			state.Apply(&msg)
			continue
		}
		filtered = append(filtered, history[i])
	}
	if c.Instructions.Preamble != "" {
		state.RemoveRuntimeSections()
	}
	if prompt := state.Prompt(); prompt != "" && prompt != c.System {
		if c.System != "" {
			c.System += "\n\n"
		}
		c.System += prompt
	}
	return filtered
}

func (c Client) payload(history []agent.Message, tools []agent.Tool, meta catalog.Model) (string, []byte, error) {
	if len(tools) > 0 && c.usesQwen3Tools() {
		c.System += "\n\n" + qwen3ToolProtocol
	}
	switch c.API {
	case "anthropic-messages", "openai-completions", bedrock.API:
		if meta.MaxTokens > 0 && meta.ContextWindow > 0 {
			meta.MaxTokens = meta.OutputLimit(agent.ProviderTokens(history, c.System, tools))
		}
	}
	history = c.replaySystem(history)
	var path string
	var body object
	switch c.API {
	case bedrock.API:
		meta.ID, meta.Provider = c.Model, c.Provider
		if c.BaseURL == "" {
			url, err := bedrock.Endpoint(c.Model, c.Bedrock.Profile, meta.BaseURL)
			if err != nil {
				return "", nil, err
			}
			c.BaseURL = url
		}
		if meta.MaxTokens > 0 && (c.Bedrock.MaxTokens == 0 || c.Bedrock.MaxTokens > meta.MaxTokens) {
			c.Bedrock.MaxTokens = meta.MaxTokens
		}
		input := bedrock.Request{
			Options:         c.Bedrock,
			Model:           meta,
			System:          c.System,
			Thinking:        c.Thinking,
			ThinkingBudgets: c.ThinkingBudgets,
			GovCloud:        strings.Contains(c.BaseURL, ".us-gov-"),
		}
		var err error
		path, body, err = input.Build(history)
		if err != nil {
			return "", nil, err
		}
	case mistralAPI:
		path, body = c.mistral(history, meta)
	case piMessagesAPI:
		path, body = c.piMessages(history, tools)
	case "google-generative-ai", vertexAPI:
		path, body = c.google(history)
	case codexAPI:
		path, body = c.codex(history, meta)
	case interactionsAPI:
		path, body = c.interactions(history, tools, meta)
	case "openai-responses", azure.Responses:
		path, body = c.responses(history)
	case "anthropic-messages":
		path, body = c.anthropic(history, meta)
	case "openai-completions":
		path, body = c.completions(history, meta)
	default:
		return "", nil, fmt.Errorf("unknown API %q", c.API)
	}
	if err := c.addFunctionTools(body, tools, meta); err != nil {
		return "", nil, err
	}
	base := strings.TrimRight(c.BaseURL, "/")
	if c.API == codexAPI && base == "" {
		base = "https://chatgpt.com/backend-api"
	}
	if c.API == interactionsAPI && base == "" {
		base = "https://generativelanguage.googleapis.com/v1beta"
	}
	if c.API == vertexAPI {
		base = vertexBase(base)
	}
	if c.usesAzure() {
		endpoint, err := azure.BaseURL(base)
		if err != nil {
			return "", nil, err
		}
		base = endpoint
		body["model"] = c.Azure.Deployment(c.Model)
		if c.API == azure.Responses {
			path = c.Azure.ResponsesPath()
		}
	}
	c.cacheHints(body, base)
	data, err := json.Marshal(body)
	if err != nil {
		return "", nil, err
	}
	if limit := meta.InputLimits.MaxRequestBytes; limit > 0 && len(data) > limit {
		return "", nil, fmt.Errorf("request size %d exceeds %s limit of %d bytes", len(data), c.Model, limit)
	}
	return base + path, data, nil
}

func (c Client) decode(r io.Reader, delta func(string), m *agent.Message, meta catalog.Model) ([]agent.Block, error) {
	switch c.API {
	case bedrock.API:
		return c.readBedrock(r, delta, m)
	case mistralAPI:
		return c.readMistral(r, delta, m)
	case piMessagesAPI:
		return c.readPiMessages(r, delta, m, meta)
	case "google-generative-ai", vertexAPI:
		return googleStream(r, delta, m, c.updates)
	case "anthropic-messages":
		return anthropicStream(r, delta, m, c.updates)
	case interactionsAPI:
		return c.readInteractions(r, delta, m)
	case "openai-responses", azure.Responses, codexAPI:
		return responsesStream(r, delta, m, c.updates)
	default:
		return c.readCompletion(r, delta, m, meta)
	}
}

func stream(r io.Reader, consume func([]byte) error) error {
	scan := bufio.NewScanner(r)
	scan.Buffer(nil, 8<<20)
	for scan.Scan() {
		line, ok := strings.CutPrefix(scan.Text(), "data:")
		if !ok {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "[DONE]" {
			return nil
		}
		if err := consume([]byte(line)); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
	if err := scan.Err(); err != nil {
		return err
	}
	return io.ErrUnexpectedEOF
}

func call(id, name, args string) (agent.Block, error) {
	if args == "" {
		args = "{}"
	}
	if id == "" || name == "" || !json.Valid([]byte(args)) {
		return agent.Block{}, errors.New("invalid model tool call")
	}
	return agent.Block{Type: "toolCall", ID: id, Name: name, Arguments: json.RawMessage(args)}, nil
}
