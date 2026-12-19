package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuthReadOnly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	data := `{"openai-codex":{"type":"oauth","access":"old-fixture","refresh":"unused","expires":0},"openai":{"type":"api_key","key":"$MISSING_PI_AUTH_TEST_VAR"}}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_BEARER_TOKEN_BEDROCK", "")
	t.Setenv("AWS_REGION", "us-east-1")
	t.Setenv("AWS_PROFILE", "fixture")
	t.Setenv("GOOGLE_CLOUD_API_KEY", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", path)
	t.Setenv("GOOGLE_CLOUD_LOCATION", "global")
	t.Setenv("GOOGLE_CLOUD_PROJECT", "fixture")
	for _, tc := range []struct {
		provider                     string
		credentials                  bool
		code                         int
		status, kind, reason, secret string
	}{
		{"openai-codex", false, 0, "ready", "oauth", "", ""},
		{"openai-codex", true, 0, "ready", "oauth", "", "old-fixture"},
		{"amazon-bedrock", false, 0, "ready", "api_key", "", ""},
		{"amazon-bedrock", true, 1, "not_ready", "", "credential_not_available", ""},
		{"google-vertex", false, 0, "ready", "api_key", "", ""},
		{"google-vertex", true, 1, "not_ready", "", "credential_not_available", ""},
		{"openai", false, 1, "not_ready", "", "credentials_not_configured", ""},
		{"unknown", false, 1, "not_ready", "", "provider_not_found", ""},
	} {
		args := []string{"--agent-dir", dir, "auth", "check", tc.provider, "--json", "--no-refresh"}
		if tc.credentials {
			args = append(args, "--credentials")
		}
		var out bytes.Buffer
		err := Run(t.Context(), args, nil, &out, io.Discard)
		var exit *AuthStatusError
		if tc.code == 0 && err != nil || tc.code != 0 && (!errors.As(err, &exit) || exit.Code != tc.code) {
			t.Errorf("%v: %v", args, err)
		}
		var status authStatus
		if json.Unmarshal(out.Bytes(), &status) != nil ||
			status != (authStatus{tc.status, tc.provider, tc.reason, tc.kind, tc.secret}) {
			t.Errorf("%v: %s", args, out.String())
		}
		if !tc.credentials && strings.Contains(out.String(), "old-fixture") {
			t.Fatal("secret in ordinary check")
		}
	}
	var out bytes.Buffer
	err := Run(
		t.Context(),
		[]string{"auth", "check", "openai-codex", "--agent-dir", dir, "--credentials", "--no-refresh"},
		nil,
		&out,
		io.Discard,
	)
	if err != nil || out.String() != "old-fixture\n" {
		t.Fatal("plaintext credential output", err)
	}
	entries, err := os.ReadDir(dir)
	raw, readErr := os.ReadFile(path)
	if err != nil || readErr != nil || len(entries) != 1 || string(raw) != data {
		t.Fatal("read-only check modified the profile")
	}
}

func TestAuthParsing(t *testing.T) {
	for _, args := range [][]string{{"check", "--api-key", "openai"}, {"print-api-key", "openai", "--json"}, {"logout", "a", "b"}, {"print-bearer-token", "openai", "--min-expiry", "-1h"}, {"check", "openai", "--min-expiry", "2m"}} {
		if _, err := parseAuthOptions(args[0], args[1:], io.Discard); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	o, err := parseAuthOptions("print-bearer-token", []string{"openai-codex"}, io.Discard)
	if err != nil || o.expiry != 30*time.Minute {
		t.Fatal(o.expiry, err)
	}
	dir := filepath.Join(t.TempDir(), "absent")
	t.Setenv("OPENAI_API_KEY", "fixture")
	var out bytes.Buffer
	err = Run(
		t.Context(),
		[]string{"auth", "check", "--agent-dir", dir, "--model", "openai/gpt-5.5", "--json", "--no-refresh"},
		nil,
		&out,
		io.Discard,
	)
	if err != nil || !strings.Contains(out.String(), `"provider":"openai"`) ||
		strings.Contains(out.String(), "fixture") {
		t.Fatal(out.String(), err)
	}
	if _, err = os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected auth directory")
	}
}
