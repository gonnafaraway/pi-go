package desktop

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/wailsapp/go-webview2/pkg/edge"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/roam"
)

//go:embed signin.js
var signInScript string

const (
	checkPath       = "/_pi-roam/signed-in"
	legacyCheckPath = "/_p4/signed-in"
)

type localPi interface {
	Origin(context.Context) (string, error)
	OwnerLink(context.Context) (string, error)
}

// dispatch is the only handoff from the connection worker to the UI thread.
func (w *window) dispatch(ctx context.Context, action func()) {
	select {
	case w.actions <- action:
		w.post(wmAction)
	case <-ctx.Done():
	}
}

func (w *window) startLogin(ctx context.Context, client localPi) {
	w.browser.NavigationCompletedCallback = func(*edge.ICoreWebView2, *edge.ICoreWebView2NavigationCompletedEventArgs) {
		w.browser.NavigationCompletedCallback = nil
		go w.connect(ctx, client)
	}
	w.documents = documentPolicy{}
	w.browser.NavigateToString(waitingPage)
}

func (w *window) connect(ctx context.Context, client localPi) {
	for ctx.Err() == nil {
		origin, err := client.Origin(ctx)
		if err == nil {
			err = w.signIn(ctx, client, origin)
		}
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			w.dispatch(ctx, func() {
				w.browser.MessageCallback = nil
				w.browser.NavigationCompletedCallback = nil
				_ = w.browser.GetController().PutIsVisible(true)
				w.documents = documentPolicy{origin: origin}
				w.browser.Navigate(origin + "/")
			})
			return
		}
		if errors.Is(err, roam.ErrReply) || errors.Is(err, roam.ErrUnproven) {
			w.post(wmRefused)
			return
		}
		if origin != "" {
			w.dispatch(ctx, func() {
				w.browser.NavigationCompletedCallback = nil
				w.browser.MessageCallback = nil
				_ = w.browser.GetController().PutIsVisible(true)
				w.documents = documentPolicy{}
				w.browser.NavigateToString(waitingPage)
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

var errCheck = errors.New("local sign-in check unavailable")

func (w *window) signIn(ctx context.Context, client localPi, origin string) error {
	switch w.evaluate(ctx, browserRequest{Origin: origin}) {
	case "valid":
		return nil
	case "none", "refused":
		// Only an absent or explicitly rejected sign-in can mint an owner link.
	default:
		return errCheck
	}
	link, err := client.OwnerLink(ctx)
	if err != nil {
		return err
	}
	address, token, found := strings.Cut(link, "#")
	if !found || token == "" ||
		(address != origin+"/_p4/sign-in/owner/" && address != origin+"/_pi-roam/sign-in/owner/") {
		return roam.ErrReply
	}
	switch w.evaluate(ctx, browserRequest{Origin: origin, Address: address, Token: token}) {
	case "kept":
		return nil
	case "refused":
		return roam.ErrReply
	default:
		return errCheck
	}
}

type browserRequest struct {
	Origin  string `json:"origin"`
	Check   string `json:"check"`
	Address string `json:"address,omitempty"`
	Token   string `json:"token,omitempty"`
	ID      string `json:"id"`
}

// evaluate correlates one completion with one document request. A stale
// navigation or unsolicited web message cannot complete a later check.
// Neither the owner link nor the retained login is put in browser history.
func (w *window) evaluate(parent context.Context, req browserRequest) string {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	req.Check = w.loginPath
	req.ID = rand.Text()
	data, err := json.Marshal(req)
	if err != nil {
		return "failed"
	}
	result := make(chan string, 1)
	w.dispatch(ctx, func() {
		w.browser.MessageCallback = func(message string) {
			if answer, ok := strings.CutPrefix(message, req.ID+":"); ok {
				w.browser.MessageCallback = nil
				result <- answer
			}
		}
		run := func() {
			if ctx.Err() == nil {
				w.browser.Eval("(" + signInScript + ")(" + string(data) + ")")
			}
		}
		if req.Address != "" {
			run()
			return
		}
		_ = w.browser.GetController().PutIsVisible(false)
		w.browser.NavigationCompletedCallback = func(*edge.ICoreWebView2, *edge.ICoreWebView2NavigationCompletedEventArgs) {
			w.browser.NavigationCompletedCallback = nil
			w.documents = documentPolicy{}
			run()
		}
		w.documents = documentPolicy{origin: req.Origin, loginPath: req.Check}
		w.browser.Navigate(req.Origin + req.Check)
	})
	select {
	case answer := <-result:
		return answer
	case <-ctx.Done():
		return "failed"
	}
}
