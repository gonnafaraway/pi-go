package llm

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func (c Client) google(history []agent.Message, tools []agent.Tool) (string, object) {
	var contents []object
	for _, m := range history {
		role := "user"
		if m.Role == "assistant" {
			role = "model"
		}
		var parts []object
		if m.Role == "toolResult" {
			key := "output"
			if m.IsError {
				key = "error"
			}
			response := object{"name": m.ToolName, "response": object{key: toolText(m.Content)}}
			if m.ToolCallID != "" && !strings.HasPrefix(m.ToolCallID, "pi_generated_") {
				response["id"] = m.ToolCallID
			}
			parts = append(parts, object{"functionResponse": response})
		}
		for _, b := range m.Content {
			var part object
			switch b.Type {
			case "text":
				if m.Role == "toolResult" {
					continue
				}
				part = object{"text": b.Text}
				if b.TextSignature != "" && m.Model == c.Model && m.Provider == c.Provider {
					part["thoughtSignature"] = b.TextSignature
				}
			case "thinking":
				if b.Redacted || m.Provider != c.Provider || m.Model != c.Model {
					continue
				}
				part = object{"thought": true, "text": b.Thinking}
				if b.ThinkingSignature != "" {
					part["thoughtSignature"] = b.ThinkingSignature
				}
			case "image":
				part = object{"inlineData": object{"mimeType": b.MIMEType, "data": b.Data}}
			case "toolCall":
				fn := object{"name": b.Name, "args": b.Arguments}
				if b.ID != "" && !strings.HasPrefix(b.ID, "pi_generated_") {
					fn["id"] = b.ID
				}
				part = object{"functionCall": fn}
				if b.ThoughtSignature != "" && m.Model == c.Model && m.Provider == c.Provider {
					part["thoughtSignature"] = b.ThoughtSignature
				}
			default:
				continue
			}
			parts = append(parts, part)
		}
		if len(parts) == 0 {
			continue
		}
		if n := len(contents); n > 0 && contents[n-1]["role"] == role {
			prev, _ := contents[n-1]["parts"].([]object)
			contents[n-1]["parts"] = append(prev, parts...)
		} else {
			contents = append(contents, object{"role": role, "parts": parts})
		}
	}
	body := object{"contents": contents}
	if c.System != "" {
		body["systemInstruction"] = object{"parts": []object{{"text": c.System}}}
	}
	if len(tools) > 0 {
		var functions []object
		for _, t := range tools {
			functions = append(
				functions,
				object{"name": t.Name, "description": t.Description, "parametersJsonSchema": t.Parameters},
			)
		}
		body["tools"] = []object{{"functionDeclarations": functions}}
	}
	meta, _ := catalog.Lookup(c.Provider, c.Model)
	if thinking := googleThinking(meta, c.Model, c.Thinking); thinking != nil {
		body["generationConfig"] = object{"thinkingConfig": thinking}
	}
	return "/models/" + url.PathEscape(strings.TrimPrefix(c.Model, "models/")) + ":streamGenerateContent?alt=sse", body
}

func googleStream(r io.Reader, delta func(string), m *agent.Message, listeners ...*updates) ([]agent.Block, error) {
	var u *updates
	if len(listeners) > 0 {
		u = listeners[0]
	}
	var blocks []agent.Block
	var current strings.Builder
	complete := false
	err := stream(r, func(data []byte) error {
		var e struct {
			ResponseID     string `json:"responseId"`
			ModelVersion   string
			Error          *struct{ Message string }
			PromptFeedback struct{ BlockReason string }
			Candidates     []struct {
				FinishReason string
				Content      struct {
					Parts []struct {
						Text, ThoughtSignature string
						Thought                bool
						FunctionCall           *struct {
							ID, Name string
							Args     json.RawMessage
						}
					}
				}
			}
			UsageMetadata *struct{ PromptTokenCount, CachedContentTokenCount, CandidatesTokenCount, ThoughtsTokenCount, TotalTokenCount int }
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return err
		}
		if m.ResponseID == "" {
			m.ResponseID = e.ResponseID
		}
		if e.ModelVersion != "" {
			m.ResponseModel = e.ModelVersion
		}
		if e.Error != nil {
			return fmt.Errorf("gemini: %s", e.Error.Message)
		}
		if reason := e.PromptFeedback.BlockReason; reason != "" {
			return fmt.Errorf("prompt blocked: %s", reason)
		}
		if u := e.UsageMetadata; u != nil {
			m.Usage = &agent.Usage{
				Input:       max(0, u.PromptTokenCount-u.CachedContentTokenCount),
				Output:      u.CandidatesTokenCount + u.ThoughtsTokenCount,
				Reasoning:   u.ThoughtsTokenCount,
				CacheRead:   u.CachedContentTokenCount,
				TotalTokens: u.TotalTokenCount,
			}
		}
		if e.UsageMetadata != nil {
			u.setUsage(m.Usage)
		}
		if len(e.Candidates) == 0 {
			return nil
		}
		first := e.Candidates[0]
		for _, p := range first.Content.Parts {
			if fn := p.FunctionCall; fn != nil {
				if fn.ID == "" {
					fn.ID = "pi_generated_" + rand.Text()
				}
				b, err := call(fn.ID, fn.Name, string(fn.Args))
				if err != nil {
					return err
				}
				b.ThoughtSignature = p.ThoughtSignature
				u.push(len(blocks), "toolcall", string(fn.Args), fn.ID, fn.Name)
				blocks = append(blocks, b)
			} else if p.Text != "" || p.ThoughtSignature != "" {
				kind := "text"
				if p.Thought {
					kind = "thinking"
				} else {
					delta(p.Text)
				}
				if len(blocks) == 0 || blocks[len(blocks)-1].Type != kind {
					current.Reset()
					blocks = append(blocks, agent.Block{Type: kind})
				}
				pos := len(blocks) - 1
				b := &blocks[pos]
				current.WriteString(p.Text)
				u.push(pos, kind, p.Text, "", "")
				if p.Thought {
					b.Thinking = current.String()
					if p.ThoughtSignature != "" {
						b.ThinkingSignature = p.ThoughtSignature
					}
				} else {
					b.Text = current.String()
					if p.ThoughtSignature != "" {
						b.TextSignature = p.ThoughtSignature
					}
				}
			}
		}
		m.RawStopReason = first.FinishReason
		switch first.FinishReason {
		case "":
			return nil
		case "MAX_TOKENS":
			m.StopReason = "length"
			fallthrough
		case "STOP":
			complete = true
			return io.EOF
		default:
			return fmt.Errorf("incomplete Gemini response: %s", first.FinishReason)
		}
	})
	if err != nil {
		return nil, err
	}
	if !complete {
		return nil, io.ErrUnexpectedEOF
	}
	return blocks, nil
}
