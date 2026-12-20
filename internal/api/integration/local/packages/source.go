// Package packages resolves Pi package sources and their declared resources.
package packages

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

type source struct{ kind, key, spec, ref, name string }

var npmSpec = regexp.MustCompile(`^((?:@[a-zA-Z0-9._-]+/)?[a-zA-Z0-9_][a-zA-Z0-9._-]*)(?:@[a-zA-Z0-9._+~^*-]+)?$`)

func parse(base, raw string) (source, error) {
	if raw == "" {
		return source{}, errors.New("empty package source")
	}
	if spec, ok := strings.CutPrefix(raw, "npm:"); ok {
		m := npmSpec.FindStringSubmatch(spec)
		if m == nil {
			return source{}, errors.New("invalid npm package name or version")
		}
		return source{kind: "npm", key: "npm:" + m[1], spec: spec, name: m[1]}, nil
	}
	if strings.HasPrefix(raw, "git:") || strings.HasPrefix(raw, "https://") {
		addr := strings.TrimPrefix(raw, "git:")
		if !strings.HasPrefix(addr, "https://") {
			addr = "https://" + addr
		}
		repo, ref, _ := strings.Cut(addr, "@")
		u, err := url.Parse(repo)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Path == "" || u.RawQuery != "" || u.Fragment != "" ||
			strings.HasPrefix(ref, "-") ||
			strings.ContainsAny(ref, " \\:\r\n") {
			return source{}, errors.New("invalid git package or ref")
		}
		return source{kind: "git", key: strings.TrimSuffix(repo, ".git"), spec: repo, ref: ref}, nil
	}
	if strings.HasPrefix(raw, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return source{}, err
		}
		raw = filepath.Join(home, raw[2:])
	}
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(base, raw)
	}
	path, err := filepath.Abs(raw)
	return source{kind: "local", key: path, spec: path}, err
}

func run(ctx context.Context, dir, bin string, args ...string) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "GIT_TERMINAL_PROMPT=0")
	data, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", bin, err, strings.TrimSpace(string(data)))
	}
	return nil
}

// Publish a cache generation only after its checkout and dependencies succeed.
func (s source) resolve(ctx context.Context, base string, update, offline bool) (string, error) {
	if s.kind == "local" {
		_, err := os.Stat(s.spec)
		return s.spec, err
	}
	cache := s.cacheDir(base)
	pointer := filepath.Join(cache, "current")
	sub := "repo"
	if s.kind == "npm" {
		sub = filepath.Join("node_modules", s.name)
	}
	if !update || offline {
		if b, err := os.ReadFile(pointer); err == nil && generation.Match(b) {
			path := filepath.Join(cache, string(b), sub)
			if _, err = os.Stat(path); err == nil {
				return path, nil
			}
		}
	}
	if offline {
		return "", errors.New("package unavailable offline")
	}
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return "", err
	}
	lock, err := lockCache(ctx, cache)
	if err != nil {
		return "", err
	}
	defer func() { _ = lock.Close() }()
	stage, err := os.MkdirTemp(cache, "release-")
	if err != nil {
		return "", err
	}
	published := false
	defer func() {
		if !published {
			_ = os.RemoveAll(stage)
		}
	}()
	root := filepath.Join(stage, sub)
	if s.kind == "npm" {
		if err = os.WriteFile(filepath.Join(stage, "package.json"), []byte(`{"private":true}`), 0o600); err != nil {
			return "", err
		}
		err = run(
			ctx,
			stage,
			"npm",
			"install",
			"--no-audit",
			"--no-fund",
			"--ignore-scripts",
			"--legacy-peer-deps",
			"--",
			s.spec,
		)
	} else {
		err = run(ctx, stage, "git", "clone", "--quiet", "--", s.spec, "repo")
		if err == nil && s.ref != "" {
			ref := s.ref
			if run(ctx, root, "git", "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+ref) == nil {
				ref = "refs/remotes/origin/" + ref
			}
			err = run(ctx, root, "git", "checkout", "--detach", ref, "--")
		}
		if err == nil {
			if _, statErr := os.Stat(filepath.Join(root, "package.json")); statErr == nil {
				err = run(
					ctx,
					root,
					"npm",
					"install",
					"--no-audit",
					"--no-fund",
					"--ignore-scripts",
					"--legacy-peer-deps",
					"--omit=dev",
				)
			}
		}
	}
	if err != nil {
		return "", err
	}
	if _, err = os.Stat(root); err != nil {
		return "", err
	}
	if err = os.WriteFile(filepath.Join(stage, releaseMarker), []byte(filepath.Base(cache)), 0o600); err != nil {
		return "", err
	}
	if err = atomicWrite(pointer, []byte(filepath.Base(stage))); err != nil {
		return "", err
	}
	published = true
	return root, nil
}

func atomicWrite(file string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(file), ".pi-go-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, writeErr := tmp.Write(data)
	if err = errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}
