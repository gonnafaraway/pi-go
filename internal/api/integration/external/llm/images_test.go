package llm_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
)

func TestImageProtocols(t *testing.T) {
	for _, tc := range []struct {
		provider, id, path, reply string
		want                      int
	}{
		{"openrouter", "black-forest-labs/flux-3-1-image", "/images", `{"data":[{"b64_json":"YQ==","media_type":"image/png"},{"b64_json":"data:image/webp;base64,YQ=="}],"usage":{"cost":0.25,"prompt_tokens":12,"prompt_tokens_details":{"cached_tokens":7,"cache_write_tokens":2}}}`, 2},
		{"openrouter", "google/gemini-2.5-flash-image", "/chat/completions", `{"id":"c1","choices":[{"finish_reason":"stop","message":{"content":"caption","images":[{"image_url":"data:image/png;base64,YQ=="},{"image_url":{"url":"data:image/webp;base64,YQ=="}},{"image_url":{"url":"https://invalid.invalid/"}}]}}],"usage":{"completion_tokens":12,"completion_tokens_details":{"image_tokens":9,"reasoning_tokens":2},"cost":0.125,"is_byok":true,"cost_details":{"upstream_inference_cost":0.125}}}`, 3},
		{"radius", "flux-3-1-image", "/image", `{"responseId":"r1","output":[{"type":"image","data":"YQ==","mimeType":"image/png"}],"usage":{"cost":{"total":0.25}}}`, 1},
	} {
		t.Run(tc.path, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if r.Method != "POST" || r.URL.Path != tc.path || r.Header.Get("Authorization") != "Bearer test" ||
					json.NewDecoder(r.Body).Decode(&body) != nil ||
					body["model"] != tc.id {
					t.Error(r.URL, body)
				}
				switch tc.path {
				case "/images":
					if body["prompt"] != "one\n\ntwo" || body["resolution"] != "1K" ||
						body["input_references"] == nil ||
						body["aspect_ratio"] != "1:1" {
						t.Error(body)
					}
				case "/chat/completions":
					if body["stream"] != false || fmt.Sprint(body["modalities"]) != "[image text]" ||
						body["image_config"] == nil {
						t.Error(body)
					}
				case "/image":
					if body["context"] == nil || body["options"] == nil {
						t.Error(body)
					}
				}
				_, _ = w.Write([]byte(tc.reply))
			}))
			defer server.Close()
			c := pi.Client{HTTP: server.Client(), BaseURL: server.URL, Provider: tc.provider, Model: tc.id, Key: "test"}
			result, err := c.GenerateImages(
				t.Context(),
				[]pi.Block{
					{Type: "text", Text: "one"},
					{Type: "image", MIMEType: "image/png", Data: "YQ=="},
					{Type: "text", Text: "two"},
				},
				pi.ImagesOptions{Size: "1K", AspectRatio: "1:1"},
			)
			if err != nil || result.StopReason != "stop" || len(result.Output) != tc.want || result.Usage == nil ||
				result.Usage.Cost.Total != 0.25 {
				t.Fatalf("%+v %v", result, err)
			}
			if tc.path == "/images" &&
				(result.Usage.CacheRead != 5 || result.Usage.Input != 5 || result.Usage.CacheWrite != 2) {
				t.Fatal(result.Usage)
			}
			if tc.path == "/chat/completions" &&
				(result.ResponseID != "c1" || result.Usage.Reasoning != 2 || *result.Usage.ImageOutput != 9 || result.Usage.TotalTokens != 12) {
				t.Fatal(result)
			}
		})
	}
}

func TestImageErrors(t *testing.T) {
	for _, tc := range []struct {
		api, body string
		status    int
	}{
		{"openrouter-images", `{"error":{"message":"busy"}}`, 503},
		{"openrouter-images", `{"data":[{"b64_json":"YQ=="}]}`, 200},
		{"pi-image", `{"output":[{"type":"text","text":"ok"},{"type":"image"}]}`, 200},
		{"openrouter-chat-images", `{"choices":[{"finish_reason":"error","native_finish_reason":"blocked"}],"usage":{"cost":0,"is_byok":false}}`, 200},
	} {
		var count atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			count.Add(1)
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		c := pi.Client{HTTP: server.Client(), BaseURL: server.URL, API: tc.api, Model: "test", Key: "test"}
		input := []pi.Block{{Type: "text", Text: "prompt"}}
		result, err := c.GenerateImages(t.Context(), input, pi.ImagesOptions{})
		if err == nil || result.StopReason != "error" || len(result.Output) != 0 {
			t.Fatal(result)
		}
		if tc.api == "openrouter-chat-images" &&
			(result.Usage == nil || !result.Usage.Cost.TotalFromProvider || result.Usage.Cost.Total != 0) {
			t.Fatal(result)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		result, err = c.GenerateImages(ctx, input, pi.ImagesOptions{})
		server.Close()
		if err == nil || result.StopReason != "aborted" || count.Load() != 1 {
			t.Fatal(result, count.Load())
		}
	}
}
