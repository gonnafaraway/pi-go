package packages

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func cacheFixture(t *testing.T, base, spec string) (source, string) {
	t.Helper()
	s, err := parse(base, spec)
	if err != nil {
		t.Fatal(err)
	}
	dir := s.cacheDir(base)
	put(t, filepath.Join(dir, "current"), "release-1")
	path := filepath.Join(dir, "release-1", "repo", ".git", "HEAD")
	if s.kind == "npm" {
		path = filepath.Join(dir, "release-1", "node_modules", s.name, "package.json")
	}
	put(t, path, "{}")
	put(t, filepath.Join(dir, "release-2", releaseMarker), filepath.Base(dir))
	put(t, filepath.Join(dir, "release-2", "owned"), "content")
	put(t, filepath.Join(dir, "release-3", "personal"), "keep")
	put(t, filepath.Join(dir, "notes"), "keep")
	return s, dir
}

func TestRemoveCleansOnlyConfiguredPackage(t *testing.T) {
	for _, tc := range []struct{ action, spec, match string }{
		{"remove", "npm:@scope/demo@1.2.3", "npm:@scope/demo"},
		{"uninstall", "git:github.com/test/demo@v3", "git:github.com/test/demo"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			base := t.TempDir()
			s, dir := cacheFixture(t, base, tc.spec)
			_, other := cacheFixture(t, base, "npm:other")
			local := filepath.Join(base, "sample")
			put(t, filepath.Join(local, "README.md"), "keep")
			sources := []any{map[string]string{"source": tc.spec}, local, "npm:other"}
			config, err := json.Marshal(map[string]any{"packages": sources})
			if err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(base, "settings.json"), string(config))
			if _, err = s.resolve(t.Context(), base, false, true); err != nil {
				t.Fatal(err)
			}
			for _, target := range []string{tc.match, local} {
				_, err = Command(t.Context(), []string{tc.action, "--agent-dir", base, "--offline", target}, io.Discard)
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range []string{"current", "release-1", "release-2"} {
				if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
					t.Error(name, err)
				}
			}
			for _, path := range []string{filepath.Join(dir, "release-3", "personal"), filepath.Join(dir, "notes"), filepath.Join(other, "current"), filepath.Join(local, "README.md")} {
				if _, err := os.Stat(path); err != nil {
					t.Error(path, err)
				}
			}
			cfg, err := read(base)
			if err != nil || len(cfg.entries) != 1 || string(cfg.entries[0]) != `"npm:other"` {
				t.Fatal(cfg, err)
			}
		})
	}
}

func TestInstallRefreshAndUninstallLocalGitFixture(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("requires git")
	}
	profile, repo := t.TempDir(), t.TempDir()
	const remote = "https://example.invalid/pi-fixture.git"
	// This test must never open the network or use a user's Git profile.
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+filepath.ToSlash(repo)+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", remote)
	git := func(args ...string) {
		t.Helper()
		if err := run(t.Context(), repo, "git", args...); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "--quiet")
	put(t, filepath.Join(repo, "extensions", "test.ts"), "export default function(){}")
	git("add", "--", "extensions/test.ts")
	git("-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "commit", "-qm", "fixture")
	t.Setenv("PI_OFFLINE", "")
	s, err := parse(profile, remote)
	if err != nil {
		t.Fatal(err)
	}
	var releases []string
	for _, action := range []string{"install", "update", "uninstall"} {
		if _, err := Command(t.Context(), []string{action, remote, "--agent-dir", profile}, io.Discard); err != nil {
			t.Fatal(action, err)
		}
		if action == "uninstall" {
			break
		}
		installed, err := s.resolve(t.Context(), profile, false, true)
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, installed)
	}
	if releases[0] == releases[1] {
		t.Fatal("expected a fresh checkout")
	}
	for _, release := range releases {
		if _, err := os.Stat(release); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("kept checkout", release, err)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, "extensions", "test.ts")); err != nil {
		t.Fatal("lost original", err)
	}
}

func TestRemoveRefusesUntrustedCacheAndContendedLock(t *testing.T) {
	base := t.TempDir()
	s, dir := cacheFixture(t, base, "npm:demo")
	other := t.TempDir()
	put(t, filepath.Join(other, "keep"), "keep")
	for _, name := range []string{"../other", "release-2/subdir", "release-3", "."} {
		put(t, filepath.Join(dir, "current"), name)
		if err := s.removeCache(t.Context(), base); err == nil {
			t.Fatal(name)
		}
		if _, err := os.Stat(filepath.Join(dir, "release-2", "owned")); err != nil {
			t.Fatal("partial cleanup", err)
		}
	}
	put(t, filepath.Join(dir, "current"), "release-1")
	lock, err := lockCache(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err = s.removeCache(ctx, base)
	_ = lock.Close()
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "release-4")
	if err := os.Symlink(other, link); err != nil {
		return
	}
	put(t, filepath.Join(dir, "current"), "release-4")
	if err := s.removeCache(t.Context(), base); err == nil {
		t.Fatal("linked release was accepted")
	}
	if _, err := os.Stat(filepath.Join(other, "keep")); err != nil {
		t.Fatal(err)
	}
}
