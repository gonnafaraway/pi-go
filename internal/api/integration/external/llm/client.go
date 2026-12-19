// Package llm translates Pi messages to provider HTTP protocols.
package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

type Client struct {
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

func (c Client) ModelIdentity() (string, string, string) { return c.Provider, c.Model, c.Thinking }

func (c Client) MaxOutputTokens() int {
	meta, _ := catalog.Lookup(c.Provider, c.Model)
	return meta.MaxTokens
}

func (c Client) ContextSize() int {
	meta, _ := catalog.Lookup(c.Provider, c.Model)
	return meta.ContextWindow
}

type object = map[string]any

func (c Client) complete(
	ctx context.Context,
	history []agent.Message,
	tools []agent.Tool,
	delta func(string),
) (agent.Message, error) {
	if c.HTTP == nil {
		return agent.Message{}, errors.New("missing HTTP client")
	}
	api := c.API
	if api == "" && c.Provider == "radius" {
		api = piMessagesAPI
	}
	if api == "" && c.Provider == "anthropic" {
		api = "anthropic-messages"
	}
	if api == "" && c.Provider == "google" {
		api = "google-generative-ai"
	}
	meta, known := catalog.Lookup(c.Provider, c.Model)
	if known {
		var err error
		history, err = fitHistory(history, meta)
		if err != nil {
			return agent.Message{}, err
		}
	}
	var path string
	var body object
	switch api {
	case piMessagesAPI:
		path, body = c.piMessages(history, tools)
	case "google-generative-ai":
		path, body = c.google(history, tools)
	case "openai-responses":
		path, body = c.responses(history, tools)
	case "anthropic-messages":
		path, body = c.anthropic(history, tools)
	case "", "openai-completions":
		path, body = c.openAI(history, tools)
	default:
		return agent.Message{}, fmt.Errorf("unknown API %q", api)
	}
	data, err := json.Marshal(body)
	if err != nil {
		return agent.Message{}, err
	}
	if limit := meta.InputLimits.MaxRequestBytes; limit > 0 && len(data) > limit {
		return agent.Message{}, fmt.Errorf("request size %d exceeds %s limit of %d bytes", len(data), c.Model, limit)
	}
	if c.Token != nil {
		c.Key, err = c.Token(ctx)
		if err != nil {
			return agent.Message{}, fmt.Errorf("resolve %s credentials: %w", c.Provider, err)
		}
	}
	if api == piMessagesAPI && c.Key == "" {
		return agent.Message{}, fmt.Errorf("no API key for provider %s", c.Provider)
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(
			ctx,
			http.MethodPost,
			strings.TrimRight(c.BaseURL, "/")+path,
			bytes.NewReader(data),
		)
		if err != nil {
			return agent.Message{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		if api == piMessagesAPI {
			req.Header.Set("Accept", "text/event-stream")
			req.Header.Set("Authorization", "Bearer "+c.Key)
		} else if c.Provider == "github-copilot" {
			copilotHeaders(req, history, c.Key)
			if api == "anthropic-messages" {
				req.Header.Set("anthropic-version", "2023-06-01")
			}
		} else if api == "google-generative-ai" {
			req.Header.Set("x-goog-api-key", c.Key)
		} else if api == "anthropic-messages" {
			req.Header.Set("x-api-key", c.Key)
			req.Header.Set("anthropic-version", "2023-06-01")
		} else if c.Key != "" {
			req.Header.Set("Authorization", "Bearer "+c.Key)
		}
		for k, v := range c.Headers {
			req.Header.Set(k, v)
		}
		resp, err := c.HTTP.Do(req)
		if err == nil && resp.StatusCode != http.StatusOK {
			msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			_ = resp.Body.Close()
			err = c.responseError(resp, msg)
		}
		if err != nil {
			if delay, ok := c.providerDelay(err, attempt+1); ok && ctx.Err() == nil {
				if err = c.Retry.wait(ctx, delay); err != nil {
					return agent.Message{}, err
				}
				continue
			}
			return agent.Message{}, err
		}
		defer func() { _ = resp.Body.Close() }()
		m := agent.Message{Model: c.Model, Provider: c.Provider}
		switch api {
		case piMessagesAPI:
			m.Content, err = c.readPiMessages(resp.Body, delta, &m, meta)
		case "google-generative-ai":
			m.API = api
			m.Content, err = googleStream(resp.Body, delta, &m, c.updates)
		case "anthropic-messages":
			m.API = "anthropic-messages"
			m.Content, err = anthropicStream(resp.Body, delta, &m, c.updates)
		case "openai-responses":
			m.API = "openai-responses"
			m.Content, err = responsesStream(resp.Body, delta, &m, c.updates)
		default:
			m.API = "openai-completions"
			m.Content, err = completionStream(resp.Body, delta, &m, c.updates)
		}
		if known && m.Usage != nil && m.Usage.Cost == nil {
			cost := meta.Estimate(*m.Usage)
			m.Usage.Cost = &cost
		}
		return m, err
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
