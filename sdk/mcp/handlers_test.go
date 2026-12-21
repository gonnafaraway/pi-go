package mcp_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/sdk/mcp"
)

func TestHandlersAcrossResourceRounds(t *testing.T) {
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int64
			Method string
			Params object
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		result := object{"supportedVersions": []string{revision}, "capabilities": object{"resources": object{}}}
		if req.Method != "server/discover" {
			if req.Method != "resources/read" || req.Params["uri"] != "test://doc" {
				t.Error(req)
			}
			switch count.Add(1) {
			case 1:
				result = object{"resultType": "input_required", "requestState": "before", "inputRequests": object{
					"user": object{
						"method": "choose",
						"params": object{"label": "цвет"},
					},
					"ping": object{"method": "ping"},
				}}
			case 2:
				answers, _ := req.Params["inputResponses"].(object)
				answer, _ := answers["user"].(object)
				if req.Params["requestState"] != "before" || answer["value"] != "синий" || answers["ping"] == nil {
					t.Error(req.Params)
				}
				result = object{"resultType": "vendor/next", "step": 2}
			case 3:
				if req.Params["requestState"] != "next" || req.Params["inputResponses"] != nil {
					t.Error(req.Params)
				}
				result = object{"contents": []object{{"text": "done"}}}
			default:
				t.Error("extra replay")
			}
		}
		_ = json.NewEncoder(w).Encode(object{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer srv.Close()
	opts := mcp.Options{
		URL: srv.URL, Protocol: revision,
		RequestHandlers: map[string]mcp.RequestHandler{
			"choose": func(_ context.Context, params json.RawMessage) (json.RawMessage, error) {
				if !strings.Contains(string(params), "цвет") {
					t.Error(string(params))
				}
				return json.RawMessage(`{"value":"синий"}`), nil
			},
		},
		ExtensionResults: map[string]mcp.ExtensionResultHandler{
			"vendor/next": func(_ context.Context, method string, raw json.RawMessage) (string, error) {
				if method != "resources/read" || !strings.Contains(string(raw), `"step":2`) {
					t.Error(method, string(raw))
				}
				return "next", nil
			},
		},
	}
	client, err := mcp.Dial(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	clear(opts.RequestHandlers)
	clear(opts.ExtensionResults)
	data, err := client.ReadResource(t.Context(), "test://doc")
	if err != nil || !strings.Contains(string(data), "done") || count.Load() != 3 {
		t.Fatal(string(data), err, count.Load())
	}
}

func serveCancellableRequest() {
	scan := bufio.NewScanner(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	for scan.Scan() {
		var req request
		if json.Unmarshal(scan.Bytes(), &req) != nil {
			os.Exit(1)
		}
		switch req.Method {
		case "initialize":
			_ = enc.Encode(
				object{"id": req.ID, "result": object{"protocolVersion": "2025-06-18", "capabilities": object{}}},
			)
		case "notifications/initialized":
			_ = enc.Encode(object{"id": "waiting", "method": "confirm", "params": object{}})
		case "prompts/list":
			_ = enc.Encode(object{"method": "notifications/cancelled", "params": object{"requestId": "waiting"}})
			_ = enc.Encode(object{"id": req.ID, "result": object{"prompts": []object{{"name": "success"}}}})
		default:
			os.Exit(2)
		}
	}
}

func TestStatefulRequestCancellation(t *testing.T) {
	if os.Getenv("PI_TEST_MCP_HANDLER") == "1" {
		serveCancellableRequest()
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	waiting := make(chan struct{})
	stopped := make(chan error, 1)
	client, err := mcp.Dial(ctx, mcp.Options{
		Command: exe, Args: []string{"-test.run=^TestStatefulRequestCancellation$"},
		Env: map[string]string{"PI_TEST_MCP_HANDLER": "1"},
		RequestHandlers: map[string]mcp.RequestHandler{
			"confirm": func(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
				close(waiting)
				<-ctx.Done()
				stopped <- ctx.Err()
				return nil, ctx.Err()
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	select {
	case <-waiting:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	prompts, err := client.ListPrompts(ctx)
	if err != nil || len(prompts) != 1 || prompts[0].Name != "success" {
		t.Fatal(prompts, err)
	}
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) || ctx.Err() != nil {
			t.Fatal(err, ctx.Err())
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
