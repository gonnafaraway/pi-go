package desktop

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wailsapp/go-webview2/pkg/edge"
)

// This opt-in integration test uses a hidden window and a disposable WebView2
// profile. It never contacts an installed Pi or reads a user's profile.
func TestHiddenWebView(t *testing.T) {
	if os.Getenv("PI_TEST_WEBVIEW") != "1" {
		t.Skip("requires an interactive Windows session with WebView2")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprint(w, `<!doctype html><title>Fixture</title><p>Local fixture</p>`)
	}))
	defer server.Close()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var loaded atomic.Int32
	root := t.TempDir()
	err := openWindow(filepath.Join(root, "test-profile"), false, func(w *window, ctx context.Context) {
		w.browser.NavigationCompletedCallback = func(*edge.ICoreWebView2, *edge.ICoreWebView2NavigationCompletedEventArgs) {
			if loaded.Add(1) == 1 {
				w.dispatch(ctx, func() { w.browser.Navigate(server.URL) })
			} else {
				w.post(wmClose)
			}
		}
		go func() {
			select {
			case <-ctx.Done():
			case <-time.After(14 * time.Second):
				w.post(wmClose)
			}
		}()
		w.browser.NavigateToString(waitingPage)
	})
	if err != nil || loaded.Load() != 2 {
		t.Fatal("hidden navigation failed", err, loaded.Load())
	}
}
