package bedrock

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func TestBuild(t *testing.T) {
	model, _ := catalog.Lookup("amazon-bedrock", "us.anthropic.claude-opus-5-5")
	r := Request{
		Model:    model,
		Thinking: "high",
		System:   "sys",
		Options:  Options{CacheRetention: "long", ToolChoice: "any"},
	}
	history := []agent.Message{
		{Role: "assistant", Model: model.ID, API: API, Provider: model.Provider, Content: []agent.Block{
			{Type: "thinking", Thinking: "plan", ThinkingSignature: "signed"},
			{Type: "toolCall", ID: "abc+1", Name: "read", Arguments: json.RawMessage("{}")},
			{Type: "toolCall", ID: "abc+2", Name: "read", Arguments: json.RawMessage("{}")},
		}},
		{Role: "toolResult", ToolCallID: "abc+1", Content: agent.Text("ok")},
		{
			Role:       "toolResult",
			ToolCallID: "abc+2",
			IsError:    true,
			Content:    []agent.Block{{Type: "image", MIMEType: "image/png", Data: "YQ=="}},
		},
	}
	_, body, err := r.Build(history)
	if err != nil {
		t.Fatal(err)
	}
	body["toolConfig"] = r.ToolConfig(
		[]object{{"toolSpec": object{"name": "read", "inputSchema": object{"json": object{"type": "object"}}}}},
	)
	rows := body["messages"].([]object)
	if len(rows) != 2 || len(rows[1]["content"].([]object)) != 4 {
		t.Fatal(rows)
	}
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`"signature":"signed"`, `"type":"adaptive"`, `"toolUseId":"abc_1"`, `"status":"error"`, `"ttl":"1h"`, `"toolChoice":{"any":{}}`} {
		if !strings.Contains(string(data), part) {
			t.Error("missing", part, string(data))
		}
	}
}

func TestAWSRegionsAndSigning(t *testing.T) {
	t.Setenv("AWS_REGION", "eu-west-1")
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_ACCESS_KEY_ID", "EXAMPLE")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_SESSION_TOKEN", "session")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	dir := t.TempDir()
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", dir+"/credentials")
	t.Setenv("AWS_CONFIG_FILE", dir+"/config")
	base, err := Endpoint("arn:aws:bedrock:us-east-1:123:inference-profile/name", "", "")
	if err != nil || base != "https://bedrock-runtime.us-east-1.amazonaws.com" {
		t.Fatal(base, err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+"/model/demo/converse-stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := Sign(req, []byte("{}"), ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(req.Header.Get("Authorization"), "/us-east-1/bedrock/aws4_request") ||
		req.Header.Get("X-Amz-Security-Token") != "session" {
		t.Fatal("wrong signing scope")
	}
	req.URL.Host = "bedrock-runtime.us-east-1.amazonaws.com.example.org"
	if err := Sign(req, nil, ""); err == nil {
		t.Fatal("accepted untrusted endpoint")
	}
	t.Setenv("AWS_REGION", "../../host")
	if _, err := Endpoint("demo", "", ""); err == nil {
		t.Fatal("invalid region")
	}
}
