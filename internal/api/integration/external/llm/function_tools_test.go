package llm

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/azure"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/schema"
)

func samplingTool(strict string) agent.Tool {
	return agent.Tool{
		Name: "inspect",
		Parameters: schema.Object(
			map[string]schema.Schema{"path": schema.Str(), "limit": schema.Int()},
			"limit",
		),
		ConstrainedSampling: json.RawMessage(`{"type":"json_schema","strict":"` + strict + `"}`),
	}
}

func TestProviderToolSampling(t *testing.T) {
	for _, api := range []string{
		"openai-completions", "openai-responses", codexAPI, azure.Responses, "anthropic-messages",
		mistralAPI, "google-generative-ai", vertexAPI,
	} {
		t.Run(api, func(t *testing.T) {
			c := Client{API: api, Model: "gemini-live-3.1-flash"}
			meta := catalog.Model{Compat: &catalog.Compatibility{StrictMode: new(true), StrictTools: true}}
			tool := samplingTool("require")
			body := object{}
			if err := c.addFunctionTools(body, []agent.Tool{tool}, meta); err != nil {
				t.Fatal(err)
			}
			fn := body["tools"].([]object)[0]
			params := "parameters"
			switch api {
			case "openai-completions", mistralAPI:
				fn = fn["function"].(object)
			case "anthropic-messages":
				params = "input_schema"
			case "google-generative-ai", vertexAPI:
				if body["toolConfig"].(object)["functionCallingConfig"].(object)["mode"] != "VALIDATED" {
					t.Fatal(body)
				}
				fn = fn["functionDeclarations"].([]object)[0]
				params = "parametersJsonSchema"
			}
			if params != "parametersJsonSchema" && fn["strict"] != true {
				t.Fatal(fn)
			}
			if len(fn[params].(object)["required"].([]string)) != 2 ||
				len(tool.Parameters["required"].([]string)) != 1 {
				t.Fatal(fn, tool)
			}
			meta.Compat = &catalog.Compatibility{StrictMode: new(false)}
			body = object{}
			if err := c.addFunctionTools(body, []agent.Tool{tool}, meta); err == nil || len(body) != 0 {
				t.Fatal(err, body)
			}
			if err := c.addFunctionTools(body, []agent.Tool{samplingTool("prefer")}, meta); err != nil {
				t.Fatal(err)
			}
			encoded, _ := json.Marshal(body)
			if strings.Contains(string(encoded), `"strict":true`) || strings.Contains(string(encoded), "VALIDATED") {
				t.Fatal(string(encoded))
			}
		})
	}
}

func TestUnsupportedStrictSchema(t *testing.T) {
	c := Client{API: "anthropic-messages"}
	meta := catalog.Model{Compat: &catalog.Compatibility{StrictTools: true}}
	tool := samplingTool("prefer")
	tool.Parameters = schema.Object(map[string]schema.Schema{"n": schema.Int(schema.Schema{"minimum": 0})})
	body := object{}
	if err := c.addFunctionTools(body, []agent.Tool{tool}, meta); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["tools"].([]object)[0]["strict"]; ok {
		t.Fatal("unexpected strict mode")
	}
	tool.ConstrainedSampling = samplingTool("require").ConstrainedSampling
	if _, _, err := c.payload(nil, []agent.Tool{tool}, meta); err == nil || !strings.Contains(err.Error(), "minimum") {
		t.Fatal(err)
	}
}

func TestGoogleSchemaLiterals(t *testing.T) {
	params := schema.Object(map[string]schema.Schema{
		"const":  schema.Literal("value"),
		"items":  schema.Array(schema.Literal(42)),
		"source": schema.Str(schema.Schema{"default": schema.Literal("literal")}),
	})
	got, err := googleParameters(params)
	if err != nil {
		t.Fatal(err)
	}
	props := got["properties"].(object)
	if props["const"].(object)["enum"].([]any)[0] != "value" ||
		props["items"].(object)["items"].(object)["enum"].([]any)[0] != float64(42) ||
		props["source"].(object)["default"].(object)["const"] != "literal" {
		t.Fatal(got)
	}
	for id, want := range map[string]bool{"gemini-2.5-pro": false, "gemini-live-3.1-flash": true, "vendor-gemini-4-test": true, "gemma-4": false} {
		c := Client{API: "google-generative-ai", Model: id}
		if c.supportsStrictTools(catalog.Model{}) != want {
			t.Error(id)
		}
	}
}
