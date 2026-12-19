package bedrock

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

type object = map[string]any

var (
	illegalID = regexp.MustCompile(`[^a-zA-Z0-9_-]`)
	adaptive  = regexp.MustCompile(`opus-4-[678]|sonnet-4-6|(?:opus|haiku|sonnet|fable)-5`)
	cacheable = regexp.MustCompile(`claude-.*(?:-4(?:-|$)|-5(?:-|$))|claude-3-7-sonnet|claude-3-5-haiku`)
)

func validRedacted(value string) bool {
	_, err := base64.StdEncoding.DecodeString(value)
	return err == nil && value != ""
}

func callID(id string) string {
	id = illegalID.ReplaceAllString(id, "_")
	return id[:min(64, len(id))]
}

type Request struct {
	Options
	Model    catalog.Model
	System   string
	Thinking string
	GovCloud bool
}

func (r Request) Build(history []agent.Message, tools []agent.Tool) (string, object, error) {
	messages, err := r.messages(history)
	if err != nil {
		return "", nil, err
	}
	point := r.cachePoint()
	if i := len(messages) - 1; i >= 0 && messages[i]["role"] == "user" && point != nil {
		messages[i]["content"] = append(messages[i]["content"].([]object), point)
	}
	config := object{}
	if r.MaxTokens > 0 {
		config["maxTokens"] = r.MaxTokens
	}
	if r.Temperature != nil {
		config["temperature"] = *r.Temperature
	}
	body := object{"messages": messages, "inferenceConfig": config}
	if r.System != "" {
		system := []object{{"text": r.System}}
		if point != nil {
			system = append(system, point)
		}
		body["system"] = system
	}
	if len(tools) > 0 && r.ToolChoice != "none" {
		body["toolConfig"] = r.toolConfig(tools)
	}
	if fields := r.reasoning(); fields != nil {
		body["additionalModelRequestFields"] = fields
	}
	if len(r.RequestMetadata) > 0 {
		body["requestMetadata"] = r.RequestMetadata
	}
	id := strings.ReplaceAll(url.PathEscape(r.Model.ID), ":", "%3A")
	return "/model/" + id + "/converse-stream", body, nil
}

func (r Request) cachePoint() object {
	if r.CacheRetention == "none" ||
		(!cacheable.MatchString(r.Model.ID) && os.Getenv("AWS_BEDROCK_FORCE_CACHE") != "1") {
		return nil
	}
	point := object{"type": "default"}
	if r.CacheRetention == "long" || r.CacheRetention == "" && os.Getenv("PI_CACHE_RETENTION") == "long" {
		point["ttl"] = "1h"
	}
	return object{"cachePoint": point}
}

func (r Request) toolConfig(tools []agent.Tool) object {
	list := make([]object, 0, len(tools))
	for _, t := range tools {
		spec := object{"name": t.Name, "description": t.Description, "inputSchema": object{"json": t.Parameters}}
		list = append(list, object{"toolSpec": spec})
	}
	config := object{"tools": list}
	switch r.ToolChoice {
	case "":
	case "any", "auto":
		config["toolChoice"] = object{r.ToolChoice: object{}}
	default:
		config["toolChoice"] = object{"tool": object{"name": r.ToolChoice}}
	}
	return config
}

func (r Request) reasoning() object {
	if !r.Model.Reasoning {
		return nil
	}
	id, level := r.Model.ID, r.Thinking
	if level == "" {
		level = "off"
	}
	mapped := r.Model.ThinkingLevelMap[level]
	if !strings.Contains(id, "claude") && !strings.Contains(id, "gpt-") {
		if mapped == nil {
			return nil
		}
		return object{"reasoning_effort": *mapped}
	}
	if level == "off" {
		return nil
	}
	effort := level
	if mapped != nil {
		effort = *mapped
	} else if level == "minimal" {
		effort = "low"
	}
	if strings.Contains(id, "gpt-oss") {
		if effort == "xhigh" || effort == "max" {
			effort = "high"
		}
		return object{"reasoning_effort": effort}
	}
	if strings.Contains(id, "gpt-") {
		return object{"reasoning": object{"effort": effort}}
	}
	thinking := object{}
	fields := object{"thinking": thinking}
	if !r.GovCloud {
		thinking["display"] = "summarized"
	}
	if adaptive.MatchString(id) {
		thinking["type"] = "adaptive"
		fields["output_config"] = object{"effort": effort}
	} else {
		thinking["type"] = "enabled"
		thinking["budget_tokens"] = map[string]int{"minimal": 1024, "low": 2048, "medium": 8192, "high": 16384, "xhigh": 16384, "max": 16384}[level]
		fields["anthropic_beta"] = []string{"interleaved-thinking-2025-05-14"}
	}
	return fields
}

func (r Request) messages(history []agent.Message) ([]object, error) {
	rows := make([]object, 0, len(history))
	for i := 0; i < len(history); {
		m := history[i]
		var parts []object
		role := m.Role
		if role == "toolResult" {
			var images []object
			for i < len(history) && history[i].Role == "toolResult" {
				result, extra, err := r.result(history[i])
				if err != nil {
					return nil, err
				}
				parts = append(parts, result)
				images = append(images, extra...)
				i++
			}
			parts = append(parts, images...)
			role = "user"
		} else {
			i++
			if role != "user" && role != "assistant" {
				continue
			}
			for _, b := range m.Content {
				part, err := r.part(b, m)
				if err != nil {
					return nil, err
				}
				if part != nil {
					parts = append(parts, part)
				}
			}
		}
		if len(parts) > 0 {
			rows = append(rows, object{"role": role, "content": parts})
		}
	}
	return rows, nil
}

func (r Request) part(b agent.Block, m agent.Message) (object, error) {
	switch b.Type {
	case "text":
		if strings.TrimSpace(b.Text) != "" {
			return object{"text": b.Text}, nil
		}
	case "image":
		kind := strings.TrimPrefix(strings.ToLower(b.MIMEType), "image/")
		switch kind {
		case "jpeg", "png", "gif", "webp":
			return object{"image": object{"format": kind, "source": object{"bytes": b.Data}}}, nil
		default:
			return nil, fmt.Errorf("unsupported Bedrock image type %q", b.MIMEType)
		}
	case "toolCall":
		args := b.Arguments
		if len(args) == 0 {
			args = json.RawMessage("{}")
		}
		return object{"toolUse": object{"toolUseId": callID(b.ID), "name": b.Name, "input": args}}, nil
	case "thinking":
		if m.Provider != r.Model.Provider || m.Model != r.Model.ID || m.API != API {
			return nil, nil
		}
		if b.Redacted {
			if !validRedacted(b.ThinkingSignature) {
				return nil, nil
			}
			return object{"reasoningContent": object{"redactedContent": b.ThinkingSignature}}, nil
		}
		if strings.TrimSpace(b.Thinking) == "" {
			return nil, nil
		}
		text := object{"text": b.Thinking}
		if strings.Contains(r.Model.ID, "claude") {
			if b.ThinkingSignature == "" {
				return text, nil
			}
			text["signature"] = b.ThinkingSignature
		}
		return object{"reasoningContent": object{"reasoningText": text}}, nil
	}
	return nil, nil
}

func (r Request) result(m agent.Message) (object, []object, error) {
	status := "success"
	if m.IsError {
		status = "error"
	}
	var parts, images []object
	for _, b := range m.Content {
		if b.Type != "text" && b.Type != "image" {
			continue
		}
		part, err := r.part(b, m)
		if err != nil {
			return nil, nil, err
		}
		if part == nil {
			continue
		}
		if b.Type == "image" && m.IsError && strings.Contains(r.Model.ID, "claude") {
			images = append(images, part)
		} else {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		parts = []object{{"text": "(no tool output)"}}
	}
	return object{
		"toolResult": object{"toolUseId": callID(m.ToolCallID), "content": parts, "status": status},
	}, images, nil
}
