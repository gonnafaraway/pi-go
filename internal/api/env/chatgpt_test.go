package env

import (
	"io"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/integration/external/oauth"
)

func TestChatGPTGrantStaysOnResponses(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	t.Setenv("OPENAI_API_KEY", "")
	store := oauth.Store{Dir: dir}
	if err := store.Save(
		t.Context(),
		"openai",
		oauth.Credential{Type: "oauth", Access: "fixture", Expires: time.Now().Add(time.Hour).UnixMilli()},
	); err != nil {
		t.Fatal(err)
	}
	opt, err := Parse([]string{"--provider", "openai"}, io.Discard)
	if err != nil || opt.Token == nil || opt.API != "openai-responses" || opt.BaseURL != "https://api.openai.com/v1" {
		t.Fatal(opt.API, opt.BaseURL, err)
	}
	if _, err := Parse([]string{"--provider", "openai", "--api", "openai-completions"}, io.Discard); err == nil {
		t.Fatal("subscription on non-Responses route")
	}
	opt, err = Parse([]string{"--provider", "openai", "--base-url", "https://example.invalid/v1"}, io.Discard)
	if err != nil || opt.Token != nil || opt.Key != "" {
		t.Fatal("subscription on custom host", err)
	}
	opt, err = Parse(
		[]string{"--provider", "openai", "--api-key", "explicit", "--api", "openai-completions"},
		io.Discard,
	)
	if err != nil || opt.Token != nil || opt.Key != "explicit" {
		t.Fatal("explicit credential ignored", err)
	}
}
