package radius

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

func atServer(s *httptest.Server) *Remote {
	return &Remote{Client: s.Client(), Access: func(context.Context) (Access, error) {
		return Access{Gateway: s.URL, ServerID: "server", Token: "local-token"}, nil
	}}
}

func TestNoCredentialRedirect(t *testing.T) {
	var forwarded atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		forwarded.Add(1)
	}))
	defer target.Close()
	gateway := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer gateway.Close()
	remote := atServer(gateway)
	_, err := remote.GetMeta(t.Context(), "local")
	var failure *Error
	if !errors.As(err, &failure) || failure.Status != 307 {
		t.Fatal(err)
	}
	if err := remote.PutMeta(
		t.Context(),
		"local",
		map[string]any{"name": "private"},
	); !errors.As(err, &failure) ||
		failure.Status != 307 {
		t.Fatal(err)
	}
	if forwarded.Load() != 0 {
		t.Fatal("followed a backup redirect")
	}
}

func TestRequireSecureGateway(t *testing.T) {
	for _, gateway := range []string{"http://radius.example", "https://user@radius.example", "https://example.com?token=bad", "//localhost", "file:///tmp"} {
		a := Access{Gateway: gateway, ServerID: "server", Token: "secret"}
		if _, err := a.origin(); err == nil {
			t.Error(gateway)
		}
	}
}

func TestStreamUpload(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	first := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var prefix [3]byte
		if _, err := io.ReadFull(r.Body, prefix[:]); err != nil || string(prefix[:]) != "one" {
			t.Error(err, prefix)
			return
		}
		close(first)
		remainder, err := io.ReadAll(r.Body)
		if err != nil || string(remainder) != "two" {
			t.Error(err, string(remainder))
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	reader, writer := io.Pipe()
	defer func() { _ = reader.Close() }()
	done := make(chan error, 1)
	go func() {
		if _, err := io.WriteString(writer, "one"); err != nil {
			done <- err
			return
		}
		select {
		case <-first:
			_, err := io.WriteString(writer, "two")
			done <- errors.Join(err, writer.Close())
		case <-ctx.Done():
			done <- writer.CloseWithError(ctx.Err())
		}
	}()
	result, err := atServer(server).PutBatch(ctx, "local", chord.BatchInfo{To: 1}, reader)
	if err != nil || result.Type != "created" {
		t.Fatal(result, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestCancelDownload(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	stopped := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "start")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			close(stopped)
		case <-ctx.Done():
			select {
			case <-r.Context().Done():
				close(stopped)
			case <-time.After(2 * time.Second):
			}
		}
	}))
	defer server.Close()
	body, err := atServer(server).GetBatch(ctx, "local", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = body.Close() }()
	buf := make([]byte, 5)
	if _, err := io.ReadFull(body, buf); err != nil || string(buf) != "start" {
		t.Fatal(err)
	}
	cancel()
	if _, err := io.Copy(io.Discard, body); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("server still streaming after cancellation")
	}
}

func TestRejectInvalidInputsBeforeAccess(t *testing.T) {
	r := &Remote{Access: func(context.Context) (Access, error) {
		t.Fatal("unexpected access request")
		return Access{}, nil
	}}
	for _, id := range []string{"", ".", ".."} {
		if err := r.DeleteSession(t.Context(), id); err == nil {
			t.Fatal(id)
		}
	}
	if _, err := r.PutBatch(
		t.Context(),
		"valid",
		chord.BatchInfo{After: 2, To: 1},
		strings.NewReader("invalid"),
	); err == nil {
		t.Fatal("bad range")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.List(ctx, "valid"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
