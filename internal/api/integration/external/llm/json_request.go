package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

type ProviderResult struct {
	API          string       `json:"api"`
	Provider     string       `json:"provider"`
	Model        string       `json:"model"`
	ResponseID   string       `json:"responseId,omitempty"`
	Usage        *agent.Usage `json:"usage,omitempty"`
	StopReason   string       `json:"stopReason"`
	ErrorMessage string       `json:"errorMessage,omitempty"`
	Timestamp    int64        `json:"timestamp"`
}

func (c Client) resolveModel(kind string) (catalog.Model, ProviderResult) {
	m, ok := catalog.LookupKind(kind, c.Provider, c.Model)
	if !ok {
		m = catalog.Model{Type: kind, Provider: c.Provider, ID: c.Model}
	}
	if c.API != "" {
		m.API = c.API
	}
	if c.BaseURL != "" {
		m.BaseURL = c.BaseURL
	}
	return m, ProviderResult{
		API:        m.API,
		Provider:   m.Provider,
		Model:      m.ID,
		StopReason: "stop",
		Timestamp:  time.Now().UnixMilli(),
	}
}

func (r *ProviderResult) fail(ctx context.Context, err error) {
	r.StopReason = "error"
	if ctx.Err() != nil {
		r.StopReason = "aborted"
	}
	r.ErrorMessage = err.Error()
}

// postJSON sends a single request. A retry could bill a second generation.
func (c Client) postJSON(
	ctx context.Context,
	m catalog.Model,
	path string,
	body any,
	headers map[string]string,
	out any,
) error {
	if c.HTTP == nil {
		return errors.New("missing HTTP client")
	}
	if m.BaseURL == "" || m.ID == "" {
		return errors.New("model and base URL required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	if limit := m.InputLimits.MaxRequestBytes; limit > 0 && len(data) > limit {
		return fmt.Errorf("request size %d exceeds %s limit of %d bytes", len(data), m.ID, limit)
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		strings.TrimRight(m.BaseURL, "/")+path,
		bytes.NewReader(data),
	)
	if err != nil {
		return err
	}
	key := c.Key
	if c.Token != nil {
		key, err = c.Token(ctx)
		if err != nil {
			return fmt.Errorf("resolve %s credentials: %w", m.Provider, err)
		}
	}
	req.Header.Set("Content-Type", "application/json")
	if key == "" {
		return fmt.Errorf("no API key for provider %s", m.Provider)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	for _, set := range []map[string]string{m.Headers, headers, c.Headers} {
		for k, v := range set {
			req.Header.Set(k, v)
		}
	}
	client := *c.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return c.responseError(resp, msg)
	}
	const limit = 128 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if len(raw) > limit {
		return errors.New("provider response exceeds 128 MiB")
	}
	if err = json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode %s response: %w", m.API, err)
	}
	return nil
}

func piUsage(raw json.RawMessage, m catalog.Model) *agent.Usage {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return nil
	}
	count := func(key string) (int, bool) {
		var value *int
		if json.Unmarshal(fields[key], &value) != nil || value == nil {
			return 0, false
		}
		return max(0, *value), true
	}
	input, hasInput := count("input")
	output, hasOutput := count("output")
	var price struct{ Total *float64 }
	reported := json.Unmarshal(fields["cost"], &price) == nil && price.Total != nil
	if !hasInput && !hasOutput && !reported {
		return nil
	}
	u := agent.Usage{Input: input, Output: output}
	u.CacheRead, _ = count("cacheRead")
	u.CacheWrite, _ = count("cacheWrite")
	u.Reasoning, _ = count("reasoning")
	if images, ok := count("imageOutput"); ok {
		u.ImageOutput = &images
	}
	u.TotalTokens = u.Input + u.Output + u.CacheRead + u.CacheWrite
	var total *int
	if json.Unmarshal(fields["totalTokens"], &total) == nil && total != nil && *total >= 0 {
		u.TotalTokens = *total
	}
	cost := m.Estimate(u)
	if reported {
		cost = agent.Cost{}
		_ = json.Unmarshal(fields["cost"], &cost)
		cost.Total = max(0, *price.Total)
		cost.Input = max(0, cost.Input)
		cost.Output = max(0, cost.Output)
		cost.CacheRead = max(0, cost.CacheRead)
		cost.CacheWrite = max(0, cost.CacheWrite)
	}
	u.Cost = &cost
	return &u
}
