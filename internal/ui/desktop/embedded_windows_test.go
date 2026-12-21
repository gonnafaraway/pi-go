package desktop

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/wailsapp/go-webview2/pkg/edge"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
)

func TestEmbeddedWindow(t *testing.T) {
	if os.Getenv("PI_TEST_WEBVIEW") != "1" {
		t.Skip("requires WebView2")
	}
	// The native window class and COM thread live for one process.
	if os.Getenv("PI_EMBEDDED_CHILD") != "yes" {
		ctx, cancel := context.WithTimeout(t.Context(), 28*time.Second)
		defer cancel()
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestEmbeddedWindow$")
		cmd.Env = append(os.Environ(), "PI_EMBEDDED_CHILD=yes")
		if data, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, data)
		}
		return
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	log, _, err := session.Open(dir, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Append(agent.Message{Role: "user", Content: agent.Text("resume in WebView2")}); err != nil {
		t.Fatal(err)
	}
	host, stop, err := embeddedHost(t.Context(), dir, "example-project", false, testFactory())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stop() }()
	origin, err := host.Origin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	passed := false
	err = openWindow(filepath.Join(t.TempDir(), "profile"), false, func(w *window, ctx context.Context) {
		go func() {
			if err := w.signIn(ctx, host, origin); err != nil {
				t.Error(err)
				w.post(wmClose)
				return
			}
			w.dispatch(ctx, func() {
				w.browser.MessageCallback = func(value string) { passed = value == "workspace-ready"; w.post(wmClose) }
				w.browser.NavigationCompletedCallback = func(*edge.ICoreWebView2, *edge.ICoreWebView2NavigationCompletedEventArgs) {
					w.browser.Eval(`(async () => {
      for (let i=0; i<80; i++) {
        const name = document.getElementById("directory");
        const menu = document.getElementById("sessions");
        if (name?.textContent === "example-project" && !document.getElementById("submit").disabled && !menu.disabled) {
          const tools = document.getElementById("tools");
          if (i === 0 || !window.testPhase) {
            window.testPhase = 1;
            document.getElementById("new").click();
          } else if (window.testPhase === 1 && menu.options.length === 2) {
            window.testPhase = 2;
            tools.checked = true;
            menu.selectedIndex = 1;
            menu.dispatchEvent(new Event("change"));
          } else if (window.testPhase === 2 && !tools.checked && document.getElementById("messages").textContent.includes("resume in WebView2")) {
            window.chrome.webview.postMessage("workspace-ready");
            return;
          }
        }
        await new Promise(resolve => setTimeout(resolve, 50));
      }
      window.chrome.webview.postMessage("timeout");
    })()`)
				}
				w.documents = documentPolicy{origin: origin}
				w.browser.Navigate(origin + "/")
			})
		}()
	})
	if err != nil || !passed {
		t.Fatal("embedded workspace did not load", err)
	}
}
