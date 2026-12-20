// Command pi-app opens the selected local Pi Roam in a Windows WebView2 window.
package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"

	"github.com/gonnafaraway/pi-go/roam"
)

func main() {
	runtime.LockOSThread()
	client, err := roam.Choose(os.Args[1:])
	if err == nil {
		err = run(client)
	}
	if err != nil {
		alert(err.Error())
		os.Exit(1)
	}
}

func run(client roam.Client) error {
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	// The profile is keyed by the Pi data directory. No owner URL or token
	// appears in the process arguments, log output or directory name.
	profile := fmt.Sprintf("%x", sha256.Sum256([]byte(client.Dir)))
	dir := filepath.Join(cache, "pi-go", "roam", profile)
	return openWindow(dir, true, func(w *window, ctx context.Context) {
		w.browser.NavigateToString(waitingPage)
		go w.connect(ctx, client)
	})
}

func (w *window) connect(ctx context.Context, client roam.Client) {
	for {
		link, err := client.OwnerLink(ctx)
		if err == nil {
			select {
			case w.navigation <- link:
				w.post(wmNavigate)
			case <-ctx.Done():
			}
			return
		}
		if errors.Is(err, roam.ErrReply) || errors.Is(err, roam.ErrUnproven) {
			w.post(wmRefused)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func openWindow(profile string, visible bool, ready func(*window, context.Context)) error {
	if _, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString(""); err != nil {
		return errors.New("install the Microsoft Edge WebView2 Runtime to open Pi Roam")
	}
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		return err
	}
	defer windows.CoUninitialize()
	w := &window{navigation: make(chan string, 1)}
	if err := w.create(); err != nil {
		return err
	}
	defer w.destroy()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	view := edge.NewChromium()
	view.DataPath = profile
	view.SetErrorCallback(func(error) {
		if visible {
			alert("Pi Roam could not initialize the browser window.")
		}
	})
	view.SetGlobalPermission(edge.CoreWebView2PermissionStateDeny)
	if !view.Embed(w.handle) {
		return errors.New("could not initialize WebView2")
	}
	w.browser = view
	defer view.ShuttingDown()
	settings, err := view.GetSettings()
	if err != nil {
		return err
	}
	if err = settings.PutIsStatusBarEnabled(false); err != nil {
		return err
	}
	if err = settings.PutAreDefaultContextMenusEnabled(false); err != nil {
		return err
	}
	if err = settings.PutAreDevToolsEnabled(false); err != nil {
		return err
	}
	view.Resize()
	if visible {
		w.show()
	}
	ready(w, ctx)
	return w.loop()
}

const waitingPage = `<!doctype html><html lang="en"><meta charset="utf-8">
<meta name="color-scheme" content="light dark">
<style>
body { margin:0;display:grid;place-items:center;min-height:100vh;background:#f6f5f0;color:#242823;
 font:16px/1.6 "Segoe UI",sans-serif }
main { width:min(440px,80vw) } header { font-size:15px; font-weight:600; letter-spacing:.02em }
header:before { content:"";display:inline-block;width:10px;height:10px;background:#508567;border-radius:50%;margin-right:9px }
h1 { margin:28px 0 8px;line-height:1.2;font-size:32px;letter-spacing:-.03em;font-weight:600 }
p { margin:0;opacity:.78 } code { font:14px Consolas,monospace }
@media(prefers-color-scheme:dark){body{background:#1b201d;color:#eef1e8}header:before{background:#a6d9ae}}
</style><main><header>Pi Roam</header><h1>Waiting for your Pi</h1>
<p>Start the selected server with <code>pi-roam start</code>. This window will connect automatically.</p></main></html>`
