package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/roam"
)

type loginFixture struct {
	origin, owner string
	links         int
}

func (f *loginFixture) Origin(context.Context) (string, error) { return f.origin, nil }
func (f *loginFixture) OwnerLink(context.Context) (string, error) {
	f.links++
	return f.owner, nil
}

// Each invocation uses its own browser process. Only the disposable profile
// and HTTP fixture outlive a child. No real Pi or sign-in is used.
func TestSignInAcrossLaunches(t *testing.T) {
	if os.Getenv("PI_TEST_WEBVIEW") != "1" {
		t.Skip("requires WebView2")
	}
	var checks, posts, mode, redirects atomic.Int32
	other := httptest.NewServer(
		http.HandlerFunc(
			func(w http.ResponseWriter, _ *http.Request) { redirects.Add(1); w.WriteHeader(http.StatusOK) },
		),
	)
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case checkPath, legacyCheckPath:
			if (mode.Load() == 5) != (r.URL.Path == legacyCheckPath) {
				t.Error("unexpected check path", r.URL.Path)
			}
			if r.Header.Get("Authorization") == "" {
				if mode.Load() == 4 {
					http.Redirect(w, r, other.URL+checkPath, http.StatusTemporaryRedirect)
					return
				}
				http.Error(w, "sign-in required", http.StatusUnauthorized)
				return
			}
			if r.Header.Get("Authorization") != "Bearer fixture" {
				t.Error("unexpected stored login")
			}
			checks.Add(1)
			switch mode.Load() {
			case 1:
				http.Error(w, "expired", http.StatusUnauthorized)
			case 2:
				http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
			case 3:
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
			default:
				w.WriteHeader(http.StatusOK)
			}
		case "/_p4/sign-in/owner/", "/_pi-roam/sign-in/owner/":
			var body struct{ Token string }
			if r.Method != "POST" || r.URL.RawQuery != "" || json.NewDecoder(r.Body).Decode(&body) != nil ||
				body.Token != "fixture%2Fowner" {
				t.Error("unexpected redemption request")
				http.Error(w, "bad token", http.StatusForbidden)
				return
			}
			posts.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"fixture"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	temp := t.TempDir()
	launch := func(profile, expect, owner string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 22*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestSignInChild$")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		cmd.Env = append(os.Environ(), "PI_LOGIN_TEST_PROFILE="+filepath.Join(temp, profile),
			"PI_LOGIN_TEST_URL="+server.URL, "PI_LOGIN_TEST_OWNER="+owner, "PI_LOGIN_TEST_EXPECT="+expect)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", expect, err, output)
		}
	}
	launch("one", "new", server.URL+"/_p4/")
	launch("one", "stored", server.URL+"/_p4/")
	mode.Store(1)
	launch("one", "new", server.URL+"/_pi-roam/")
	mode.Store(2)
	launch("one", "failed", server.URL+"/_p4/")
	mode.Store(3)
	launch("one", "failed", server.URL+"/_p4/")
	mode.Store(4)
	launch("one", "failed", server.URL+"/_p4/")
	mode.Store(0)
	launch("one", "stored", server.URL+"/_p4/")
	launch("two", "refused", other.URL+"/_p4/")
	launch("two", "new", server.URL+"/_p4/")
	mode.Store(5)
	launch("legacy", "new", server.URL+"/_p4/")
	launch("legacy", "stored", server.URL+"/_p4/")
	if checks.Load() != 6 || posts.Load() != 4 || redirects.Load() != 0 {
		t.Fatal(checks.Load(), posts.Load(), redirects.Load())
	}
}

func TestSignInChild(t *testing.T) {
	if os.Getenv("PI_TEST_WEBVIEW") != "1" || os.Getenv("PI_LOGIN_TEST_PROFILE") == "" {
		t.Skip("subprocess only")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	f := &loginFixture{
		origin: os.Getenv("PI_LOGIN_TEST_URL"),
		owner:  os.Getenv("PI_LOGIN_TEST_OWNER") + "sign-in/owner/#fixture%2Fowner",
	}
	result := make(chan error, 1)
	err := openWindow(os.Getenv("PI_LOGIN_TEST_PROFILE"), false, func(w *window, ctx context.Context) {
		go func() {
			if filepath.Base(os.Getenv("PI_LOGIN_TEST_PROFILE")) == "legacy" {
				w.loginPath = legacyCheckPath
			}
			result <- w.signIn(ctx, f, f.origin)
			w.post(wmClose)
		}()
	})
	if err != nil {
		t.Fatal(err)
	}
	err = <-result
	switch os.Getenv("PI_LOGIN_TEST_EXPECT") {
	case "new":
		if err != nil || f.links != 1 {
			t.Fatal(err, f.links)
		}
	case "stored":
		if err != nil || f.links != 0 {
			t.Fatal(err, f.links)
		}
	case "refused":
		if !errors.Is(err, roam.ErrReply) || f.links != 1 {
			t.Fatal(err, f.links)
		}
	case "failed":
		if !errors.Is(err, errCheck) || f.links != 0 {
			t.Fatal(err, f.links)
		}
	default:
		t.Fatal("missing test expectation")
	}
}
