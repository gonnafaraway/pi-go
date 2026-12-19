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
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type Client struct {
	HTTP                                  *http.Client
	BaseURL, Key, Provider, Model, System string
}

type object = map[string]any

func (c Client) Complete(ctx context.Context, history []agent.Message, tools []agent.Tool, delta func(string)) (agent.Message, error) {
	path, body := c.openAI(history, tools)
	anthropic := c.Provider == "anthropic"
	if anthropic {
		path, body = c.anthropic(history, tools)
	}
	data, err := json.Marshal(body)
	if err != nil {
		return agent.Message{}, err
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(data))
		if err != nil {
			return agent.Message{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		if anthropic {
			req.Header.Set("x-api-key", c.Key)
			req.Header.Set("anthropic-version", "2023-06-01")
		} else if c.Key != "" {
			req.Header.Set("Authorization", "Bearer "+c.Key)
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return agent.Message{}, err
		}
		if attempt < 2 && (resp.StatusCode == 429 || resp.StatusCode >= 500) {
			_ = resp.Body.Close()
			select {
			case <-ctx.Done():
				return agent.Message{}, ctx.Err()
			case <-time.After(time.Second << attempt):
				continue
			}
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			return agent.Message{}, fmt.Errorf("%s: %s: %s", c.Provider, resp.Status, msg)
		}
		m := agent.Message{Model: c.Model, Provider: c.Provider}
		if anthropic {
			m.Content, err = readAnthropic(resp.Body, delta)
		} else {
			m.Content, err = readOpenAI(resp.Body, delta)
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
