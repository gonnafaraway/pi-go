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
	host, stop, err := embeddedHost(t.Context(), t.TempDir(), "example-project", false)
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
        if (name?.textContent === "example-project" && !document.getElementById("submit").disabled) {
          window.chrome.webview.postMessage("workspace-ready");
          return;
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
