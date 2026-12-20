package llm

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/azure"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/bedrock"
)

func (c *Client) resolveCredentials(ctx context.Context) error {
	if c.Token != nil {
		key, err := c.Token(ctx)
		if err != nil {
			return fmt.Errorf("resolve %s credentials: %w", c.Provider, err)
		}
		c.Key = key
	}
	requiresKey := c.API == piMessagesAPI || c.API == mistralAPI || c.API == vertexAPI || c.usesAzure() ||
		c.API == bedrock.API && !c.Bedrock.UseCredentialChain
	if requiresKey && c.Key == "" {
		return fmt.Errorf("no API key for provider %s", c.Provider)
	}
	return nil
}

func (c Client) setHeaders(req *http.Request, history []agent.Message) {
	req.Header.Set("Content-Type", "application/json")
	switch {
	case c.Provider == "cloudflare-ai-gateway":
		req.Header.Set("cf-aig-authorization", "Bearer "+c.Key)
	case c.API == bedrock.API:
		req.Header.Set("Accept", "application/vnd.amazon.eventstream")
		if c.Key != "" {
			req.Header.Set("Authorization", "Bearer "+c.Key)
		}
	case c.API == azure.Responses:
		req.Header.Set("api-key", c.Key)
	case c.API == interactionsAPI:
		req.Header.Set("Accept", "text/event-stream")
		if c.Key != "" {
			req.Header.Set("Authorization", "Bearer "+c.Key)
		}
	case c.API == mistralAPI:
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("Authorization", "Bearer "+c.Key)
		if c.SessionID != "" && c.Mistral.CacheRetention != "none" {
			req.Header.Set("x-affinity", c.SessionID)
		}
	case c.API == piMessagesAPI:
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("Authorization", "Bearer "+c.Key)
	case c.Provider == "github-copilot":
		copilotHeaders(req, history, c.Key)
	case c.API == vertexAPI && c.Token != nil:
		req.Header.Set("Authorization", "Bearer "+c.Key)
	case c.API == "google-generative-ai" || c.API == vertexAPI:
		req.Header.Set("x-goog-api-key", c.Key)
	case c.API == "anthropic-messages" && c.Provider == "anthropic" && c.Token != nil:
		req.Header.Set("Authorization", "Bearer "+c.Key)
		req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	case c.API == "anthropic-messages":
		req.Header.Set("x-api-key", c.Key)
	case c.Key != "":
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	if c.API == "anthropic-messages" {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	if c.SessionID != "" {
		switch c.Provider {
		case "opencode", "opencode-go":
			req.Header.Set("x-opencode-session", c.SessionID)
		case "openrouter":
			req.Header.Set("x-session-id", c.SessionID)
		}
	}
	for k, v := range c.Headers {
		req.Header.Set(k, v)
	}
}

// Provider-specific key headers are not protected by net/http's redirect policy.
func (c Client) do(req *http.Request) (*http.Response, error) {
	client := *c.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return doWithIdleTimeout(&client, req, c.HTTPIdleTimeout)
}

// Only retry before handing the first byte to the stream decoder.
func (c Client) send(
	ctx context.Context,
	history []agent.Message,
	endpoint string,
	data []byte,
) (io.ReadCloser, error) {
	for attempt := 1; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		c.setHeaders(req, history)
		if c.API == codexAPI {
			if err := c.codexHeaders(req); err != nil {
				return nil, err
			}
		}
		if c.API == interactionsAPI && req.Header.Get("Authorization") == "" {
			return nil, fmt.Errorf("no authorization for provider %s", c.Provider)
		}
		if c.API == bedrock.API && c.Bedrock.UseCredentialChain && c.Key == "" {
			if err := bedrock.Sign(req, data, c.Bedrock.Profile); err != nil {
				return nil, fmt.Errorf("sign Bedrock request: %w", err)
			}
		}
		resp, err := c.do(req)
		if err == nil {
			if resp.StatusCode == http.StatusOK {
				return resp.Body, nil
			}
			msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			_ = resp.Body.Close()
			err = c.responseError(resp, msg)
		}
		delay, ok := c.providerDelay(err, attempt)
		if !ok || ctx.Err() != nil {
			return nil, err
		}
		if err := c.Retry.wait(ctx, delay); err != nil {
			return nil, err
		}
	}
}
