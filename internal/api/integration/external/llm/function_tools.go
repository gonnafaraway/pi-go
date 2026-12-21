package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/azure"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/bedrock"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/schema"
)

var geminiVersion = regexp.MustCompile(`gemini(?:-live)?-(\d+)`)

func (c Client) supportsStrictTools(meta catalog.Model) bool {
	if c.API == "anthropic-messages" {
		return meta.Compat != nil && meta.Compat.StrictTools
	}
	if meta.Compat != nil && meta.Compat.StrictMode != nil {
		return *meta.Compat.StrictMode
	}
	switch c.API {
	case azure.Responses, codexAPI:
		return true
	case "google-generative-ai", vertexAPI:
		if m := geminiVersion.FindStringSubmatch(strings.ToLower(c.Model)); m != nil {
			version, _ := strconv.Atoi(m[1])
			return version >= 3
		}
	}
	return false
}

// Only the request schema changes. The registry and local argument
// validator retain the original optional fields.
func toolParameters(tool agent.Tool, supported bool, reject func(string, any) bool) (object, bool, error) {
	if len(tool.ConstrainedSampling) == 0 {
		return tool.Parameters, false, nil
	}
	var cfg struct{ Type, Strict string }
	if err := json.Unmarshal(tool.ConstrainedSampling, &cfg); err != nil {
		return nil, false, fmt.Errorf("tool %q sampling config: %w", tool.Name, err)
	}
	if cfg.Type != "json_schema" {
		return tool.Parameters, false, nil
	}
	err := errors.New("strict tools are unsupported")
	if supported {
		var params object
		params, err = schema.Strict(tool.Parameters, reject)
		if err == nil {
			return params, true, nil
		}
	}
	if cfg.Strict == "require" {
		return nil, false, fmt.Errorf("tool %q requires JSON-schema constrained sampling: %w", tool.Name, err)
	}
	return tool.Parameters, false, nil
}

func (c Client) addFunctionTools(body object, tools []agent.Tool, meta catalog.Model) error {
	if len(tools) == 0 {
		return nil
	}
	var reject func(string, any) bool
	switch c.API {
	case bedrock.API:
		if c.Bedrock.ToolChoice == "none" {
			return nil
		}
	case "anthropic-messages":
		reject = anthropicUnsupported
	case "openai-completions",
		"openai-responses",
		azure.Responses,
		codexAPI,
		mistralAPI,
		"google-generative-ai",
		vertexAPI:
	default:
		// Other protocols construct their own native tool definitions.
		return nil
	}

	supported := c.supportsStrictTools(meta)
	validated := false
	defs := make([]object, 0, len(tools))
	for _, tool := range tools {
		params, strict, err := toolParameters(tool, supported, reject)
		if err != nil {
			return err
		}
		fn := object{"name": tool.Name, "description": tool.Description}
		switch c.API {
		case "google-generative-ai", vertexAPI:
			if strict {
				// Strict already made a private copy.
				googleEnums(params)
			} else {
				params, err = googleParameters(params)
				if err != nil {
					return fmt.Errorf("tool %q: %w", tool.Name, err)
				}
			}
			fn["parametersJsonSchema"] = params
			validated = validated || strict
		case bedrock.API:
			fn["inputSchema"] = object{"json": params}
			if strict {
				fn["strict"] = true
			}
			fn = object{"toolSpec": fn}
		case "anthropic-messages":
			fn["input_schema"] = anthropicInputSchema(params, strict)
			if strict {
				fn["strict"] = true
			}
			if meta.Compat != nil && meta.Compat.EagerToolInput {
				fn["eager_input_streaming"] = true
			}
		case "openai-completions", mistralAPI:
			fn["parameters"] = params
			if supported || c.API == mistralAPI {
				fn["strict"] = strict
			}
			fn = object{"type": "function", "function": fn}
		default:
			fn["type"] = "function"
			fn["parameters"] = params
			if supported {
				fn["strict"] = strict
				if c.API == codexAPI && !strict {
					fn["strict"] = nil
				}
			}
		}
		defs = append(defs, fn)
	}
	if c.API == bedrock.API {
		body["toolConfig"] = c.Bedrock.ToolConfig(defs)
		return nil
	}
	if c.API == "google-generative-ai" || c.API == vertexAPI {
		body["tools"] = []object{{"functionDeclarations": defs}}
		if validated {
			body["toolConfig"] = object{"functionCallingConfig": object{"mode": "VALIDATED"}}
		}
		return nil
	}
	body["tools"] = defs
	return nil
}

func anthropicUnsupported(key string, v any) bool {
	switch key {
	case "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf", "maxItems", "uniqueItems",
		"minContains", "maxContains", "minProperties", "maxProperties":
		return true
	case "minItems":
		return v != float64(0) && v != float64(1)
	case "format":
		switch v {
		case "date-time", "time", "date", "duration", "email", "hostname", "uri", "ipv4", "ipv6", "uuid":
			return false
		default:
			return true
		}
	}
	return false
}

func anthropicInputSchema(params object, strict bool) object {
	input := params
	if !strict {
		input = object{"type": "object"}
		for _, key := range []string{"properties", "required", "additionalProperties", "$schema", "$defs", "definitions"} {
			if v, ok := params[key]; ok {
				input[key] = v
			}
		}
	}
	if input["properties"] == nil {
		input["properties"] = object{}
	}
	if input["required"] == nil {
		input["required"] = []string{}
	}
	return input
}
