package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
)

func TestSessionMCPSettings(t *testing.T) {
	var starts, lists atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int
			Method string
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			starts.Add(1)
			_, _ = fmt.Fprintf(
				w,
				`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}}`,
				req.ID,
			)
		case "notifications/initialized":
			w.WriteHeader(202)
		case "tools/list":
			lists.Add(1)
			_, _ = fmt.Fprintf(
				w,
				`{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"read","inputSchema":{"type":"object"}},{"name":"blocked","inputSchema":{"type":"object"}},{"name":"pin","inputSchema":{"type":"object"}}]}}`,
				req.ID,
			)
		default:
			t.Error(req.Method)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	global := filepath.Join(dir, "mcp.json")
	project := filepath.Join(t.TempDir(), ".pi", "mcp.json")
	config := fmt.Sprintf(
		`{"keep":true,"mcpServers":{"docs":{"url":%q,"headers":{"X-Fixture":"private-value"},"exposure":"direct","toolExposure":{"blocked*":"hidden","b*":"direct","pin":"direct"}}}}`,
		srv.URL,
	)
	if err := os.WriteFile(global, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	base, err := tools.New("read", "")
	if err != nil {
		t.Fatal(err)
	}
	files := Files{AgentDir: dir, Paths: global, ProjectFile: project}
	session, err := files.OpenSession(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Set.Close()
	manage := func(action string) {
		t.Helper()
		if err := session.Manage(t.Context(), action, "docs", LoginPrompt{}); err != nil {
			t.Fatal(action, err)
		}
	}
	check := func(mode string, connections int32) {
		t.Helper()
		set := session.Set
		if set.Exposure("mcp__docs__read") != mode || set.Exposure("mcp__docs__pin") != "direct" ||
			set.Exposure("mcp__docs__blocked") != "" || starts.Load() != connections || lists.Load() != connections {
			t.Fatal(session.Servers(), set.Definitions(), starts.Load(), lists.Load())
		}
	}
	check("direct", 1)
	manage("exposure:deferred")
	check("deferred", 1)
	manage("exposure:codemode")
	check("codemode", 1)
	saved, err := os.ReadFile(global)
	if err != nil || !strings.Contains(string(saved), `"keep": true`) ||
		!strings.Contains(string(saved), "private-value") ||
		strings.Index(string(saved), "blocked*") > strings.Index(string(saved), "b*") {
		t.Fatal("lost unrelated configuration or rule order", err)
	}
	if !session.Servers()[0].ProjectOverride {
		t.Fatal("missing trusted project option")
	}
	manage("disable-project")
	if row := session.Servers()[0]; row.State != "disabled" || !row.InProject || row.ProjectOverride ||
		len(session.Set.Definitions()) != 1 {
		t.Fatal(row)
	}
	manage("enable")
	check("codemode", 2)
	manage("exposure:direct")
	check("direct", 2)
	raw, err := os.ReadFile(project)
	if err != nil || strings.Contains(string(raw), "private-value") || strings.Contains(string(raw), srv.URL) ||
		!strings.Contains(string(raw), `"enabled": true`) || !strings.Contains(string(raw), `"exposure": "direct"`) {
		t.Fatal("incorrect project override", err)
	}
	files.Paths += string(os.PathListSeparator) + project
	restored, err := files.OpenSession(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Set.Close()
	if row := restored.Servers()[0]; row.State != "connected" || !row.InProject || row.Exposure != "direct" {
		t.Fatal(row)
	}
	if err := os.WriteFile(global, []byte(strings.Replace(config, srv.URL, srv.URL+"/other", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"exposure:codemode", "disable"} {
		if err := session.Manage(t.Context(), action, "docs", LoginPrompt{}); !errors.Is(err, errConfigChanged) {
			t.Fatal(action, err)
		}
		check("direct", 3)
	}
	after, err := os.ReadFile(project)
	if err != nil || string(after) != string(raw) {
		t.Fatal("changed the project after a conflict", err)
	}
}

func TestMCPEnableRejectsUntrustedChange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(
		path,
		[]byte(`{"mcpServers":{"local":{"command":"fixture","enabled":false}}}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	base, err := tools.New("read", "")
	if err != nil {
		t.Fatal(err)
	}
	session, err := (Files{AgentDir: dir, Paths: path}).OpenSession(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Set.Close()
	if err := session.Manage(t.Context(), "enable-project", "local", LoginPrompt{}); err == nil {
		t.Fatal("accepted untrusted project")
	}
	if err := os.WriteFile(
		path,
		[]byte(`{"mcpServers":{"local":{"command":"changed","enabled":false}}}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	if err := session.Manage(t.Context(), "enable", "local", LoginPrompt{}); !errors.Is(err, errConfigChanged) {
		t.Fatal(err)
	}
	if session.Servers()[0].State != "disabled" {
		t.Fatal("enabled a changed server")
	}
}
