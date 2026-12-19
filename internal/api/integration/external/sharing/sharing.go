// Package sharing publishes a single exported session to an explicit destination.
package sharing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const artifactURL = "https://radius.pi.dev/v1/artifacts?visibility=organization&title=Pi+session"

type Destination struct {
	token     string
	transport http.RoundTripper
	gist      func(context.Context, string) ([]byte, error)
}

func New(preference, token string) (Destination, error) {
	switch preference {
	case "gist":
		token = ""
	case "radius":
		if token == "" {
			return Destination{}, errors.New("use /login radius before sharing to Radius")
		}
	case "", "auto":
	default:
		return Destination{}, errors.New("choose gist or radius")
	}
	return Destination{token: token, gist: createGist}, nil
}

func (d Destination) Radius() bool { return d.token != "" }

// Upload never retries against a different service after the user has chosen one.
func (d Destination) Upload(ctx context.Context, path string) (string, error) {
	if d.Radius() {
		return d.uploadArtifact(ctx, path)
	}
	if d.gist == nil {
		return "", errors.New("missing Gist client")
	}
	data, err := d.gist(ctx, path)
	if err != nil {
		return "", err
	}
	return gistLinks(strings.TrimSpace(string(data)))
}

func createGist(ctx context.Context, path string) ([]byte, error) {
	file, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	cli, err := exec.LookPath("gh")
	if err != nil {
		return nil, errors.New("GitHub CLI is required to share a gist")
	}
	if err = exec.CommandContext(ctx, cli, "auth", "status").Run(); err != nil {
		return nil, errors.New("sign in with gh auth login before sharing a gist")
	}
	return exec.CommandContext(ctx, cli, "gist", "create", "--public=false", file).Output()
}

var gistURL = regexp.MustCompile(`^https://gist\.github\.com/(?:[A-Za-z0-9_-]+/)?([0-9a-fA-F]+)$`)

func gistLinks(link string) (string, error) {
	match := gistURL.FindStringSubmatch(link)
	if len(match) != 2 {
		return "", errors.New("invalid GitHub gist URL")
	}
	return viewerLink(link, match[1]), nil
}

func viewerLink(link, id string) string {
	viewer := os.Getenv("PI_SHARE_VIEWER_URL")
	if viewer == "" {
		viewer = "https://pi.dev/session/"
	}
	u, err := url.Parse(viewer)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return link
	}
	u.Fragment = id
	return u.String() + "\nGist: " + link
}

func (d Destination) uploadArtifact(ctx context.Context, path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	stat, err := file.Stat()
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, artifactURL, file)
	if err != nil {
		return "", err
	}
	req.ContentLength = stat.Size()
	req.Header.Set("Authorization", "Bearer "+d.token)
	req.Header.Set("Content-Type", "application/x-ndjson")
	client := http.Client{
		Timeout:       2 * time.Minute,
		Transport:     d.transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", fmt.Errorf("Radius upload returned HTTP %d", res.StatusCode)
	}
	var result struct {
		Artifact struct {
			URL string `json:"canonical_url"`
		} `json:"artifact"`
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&result); err != nil {
		return "", err
	}
	u, err := url.Parse(result.Artifact.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return "", errors.New("invalid Radius artifact URL")
	}
	return u.String(), nil
}
