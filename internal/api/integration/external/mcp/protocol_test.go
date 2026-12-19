package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStateless(t *testing.T) {
	for _, forced := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				ID     int
				Method string
				Params struct {
					Meta map[string]any `json:"_meta"`
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			reply := object{"id": req.ID, "jsonrpc": "2.0"}
			if req.Method == "initialize" {
				if forced {
					t.Error("unexpected initialize")
				}
				reply["error"] = object{"code": -32601, "message": "unknown method"}
			} else {
				if req.Params.Meta["io.modelcontextprotocol/protocolVersion"] != statelessVersion ||
					r.Header.Get("Mcp-Method") != req.Method ||
					r.Header.Get("Mcp-Protocol-Version") != statelessVersion {
					t.Error("metadata mismatch")
				}
				switch req.Method {
				case "server/discover":
					reply["result"] = object{
						"supportedVersions": []string{statelessVersion},
						"capabilities":      object{"tools": object{}},
					}
				case "tools/list":
					reply["result"] = object{"tools": []object{{"name": "test", "inputSchema": object{}}}}
				case "tools/call":
					if r.Header.Get("Mcp-Name") != "test" {
						t.Error("missing name")
					}
					reply["result"] = object{
						"resultType": "complete",
						"content":    []object{{"type": "text", "text": "ok"}},
					}
				default:
					t.Error(req.Method)
				}
			}
			_ = json.NewEncoder(w).Encode(reply)
		}))
		set := &Set{bindings: map[string]binding{}}
		cfg := config{URL: srv.URL}
		if forced {
			cfg.Protocol = statelessVersion
		}
		if err := set.add(t.Context(), "remote", cfg); err != nil {
			t.Fatal(err)
		}
		got, err := set.Execute(t.Context(), "mcp__remote__test", json.RawMessage("{}"))
		if err != nil || got != "ok" {
			t.Fatal(got, err)
		}
		set.Close()
		srv.Close()
	}
}
