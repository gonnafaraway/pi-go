package coding

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/service/inference"
)

func TestNetworkSettings(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, tc := range []struct {
		config      string
		idle, total time.Duration
		bad         bool
	}{
		{`{}`, 5 * time.Minute, 0, false},
		{`{"httpIdleTimeoutMs":200.9,"retry":{"provider":{"timeoutMs":400}}}`, 200 * time.Millisecond, 400 * time.Millisecond, false},
		{`{"httpIdleTimeoutMs":"1200","websocketConnectTimeoutMs":"disabled"}`, 1200 * time.Millisecond, 0, false},
		{`{"httpIdleTimeoutMs":" Disabled "}`, 0, 0, false},
		{`{"httpIdleTimeoutMs":-1}`, 0, 0, true},
		{`{"websocketConnectTimeoutMs":"NaN"}`, 0, 0, true},
		{`{"httpIdleTimeoutMs":null}`, 0, 0, true},
	} {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(tc.config), 0o600); err != nil {
			t.Fatal(err)
		}
		o, err := config.Parse([]string{"--agent-dir", dir, "--no-approve", "--provider", "ollama"}, io.Discard)
		if tc.bad {
			if err == nil {
				t.Fatal(tc.config)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		client := inference.NewClient(o.Inference())
		if client.HTTPIdleTimeout != tc.idle || client.HTTP.Timeout != tc.total {
			t.Fatal(tc.config, client.HTTPIdleTimeout, client.HTTP.Timeout)
		}
		if tc.idle == 1200*time.Millisecond &&
			(client.WebSocketConnectTimeout == nil || *client.WebSocketConnectTimeout != 0) {
			t.Fatal("socket setting ignored")
		}
		model := newController(client)
		model.SetHTTPIdleTimeout(31 * time.Second)
		model.SetTransport("sse")
		if _, err = model.Select(client.Provider, "test"); err != nil {
			t.Fatal(err)
		}
		if client.HTTPIdleTimeout != 31*time.Second || client.Transport != "sse" {
			t.Fatal("lost settings on switch")
		}
	}
}
