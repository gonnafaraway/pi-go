// Package radius connects a Chord replica to the Radius session backup API.
package radius

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/replica"
)

var (
	_ replica.Source      = (*Remote)(nil)
	_ replica.BatchWriter = (*Remote)(nil)
)

// Access is resolved for every request so the host can rotate credentials.
// Radius stamps uploads with ServerID. Use the same ID as the uploader's device.
type Access struct {
	Gateway  string
	ServerID string
	Token    string
}

type Remote struct {
	Access func(context.Context) (Access, error)
	Client *http.Client
}

// Error reports the status and protocol code without exposing response bodies.
type Error struct {
	Status int
	Code   string
}

func (e *Error) Error() string {
	return strings.TrimSpace(fmt.Sprintf("Radius sync returned HTTP %d %s", e.Status, e.Code))
}

var ErrMalformed = errors.New("malformed Radius sync response")

const maxJSON = 16 << 20

func readJSON(r io.Reader, dst any) error {
	data, err := io.ReadAll(io.LimitReader(r, maxJSON+1))
	if err != nil {
		return err
	}
	if len(data) > maxJSON || json.Unmarshal(data, dst) != nil {
		return ErrMalformed
	}
	return nil
}

func segment(id string) string {
	return strings.ReplaceAll(url.QueryEscape(id), "+", "%20")
}

func validID(s string) bool { return s != "" && s != "." && s != ".." }

func (a Access) origin() (string, error) {
	u, err := url.Parse(a.Gateway)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("invalid Radius gateway")
	}
	local := net.ParseIP(u.Hostname()).IsLoopback() || strings.EqualFold(u.Hostname(), "localhost")
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return "", errors.New("remote Radius gateways require HTTPS")
	}
	if !validID(a.ServerID) || strings.TrimSpace(a.Token) == "" {
		return "", errors.New("missing Radius server ID or token")
	}
	return u.Scheme + "://" + u.Host + "/v1/servers/" + segment(a.ServerID) + "/sync/sessions", nil
}

func (r *Remote) request(ctx context.Context, method, id, tail, kind string, body io.Reader) (*http.Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.Access == nil {
		return nil, errors.New("missing Radius access provider")
	}
	listPage := id == "" && strings.HasPrefix(tail, "?")
	if !validID(id) && !listPage {
		return nil, errors.New("invalid sync session ID")
	}
	access, err := r.Access(ctx)
	if err != nil {
		return nil, err
	}
	target, err := access.origin()
	if err != nil {
		return nil, err
	}
	if id != "" {
		target += "/" + segment(id)
	}
	req, err := http.NewRequestWithContext(ctx, method, target+tail, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+access.Token)
	req.Header.Set("Pi-Sync-Protocol", strconv.Itoa(chord.SyncProtocol))
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	// Never send a backup or its bearer to a redirect target.
	client := http.Client{}
	if r.Client != nil {
		client = *r.Client
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client.Do(req)
}

type failure struct {
	Code    string          `json:"code"`
	Details json.RawMessage `json:"details"`
}

func responseError(resp *http.Response) (*Error, json.RawMessage) {
	var data struct {
		Error failure `json:"error"`
	}
	if readJSON(resp.Body, &data) != nil {
		return &Error{Status: resp.StatusCode}, nil
	}
	return &Error{Status: resp.StatusCode, Code: data.Error.Code}, data.Error.Details
}

func (r *Remote) get(ctx context.Context, id, tail string) (io.ReadCloser, error) {
	resp, err := r.request(ctx, http.MethodGet, id, tail, "", nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && resp.StatusCode != http.StatusNoContent {
		return resp.Body, nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound && id != "" {
		return nil, fs.ErrNotExist
	}
	if resp.StatusCode == http.StatusNoContent {
		return nil, ErrMalformed
	}
	failure, _ := responseError(resp)
	return nil, failure
}

func (r *Remote) decode(ctx context.Context, id, tail string, dest any) error {
	body, err := r.get(ctx, id, tail)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	return readJSON(body, dest)
}
