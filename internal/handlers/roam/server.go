// Package roam serves the desktop chat API on a loopback-only HTTP listener.
package roam

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
)

type Workspace interface {
	Models(context.Context) ([]string, error)
	Sessions(context.Context) (string, []agent.SessionSummary, error)
	Resume(context.Context, string) error
	History() []agent.Message
	Reset() error
	Prompt(context.Context, string, string, bool, func(agent.Event)) error
}

type Server struct {
	http                      *http.Server
	origin, prefix, directory string
	workspace                 Workspace
	token                     string
	ownerMu                   sync.Mutex
	owner                     string
	active                    sync.Mutex
	cancel                    context.CancelFunc
	done                      chan error
}

func Start(
	parent context.Context,
	workspace Workspace,
	directory string,
	assets http.Handler,
	legacy bool,
) (*Server, error) {
	if err := parent.Err(); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	s := &Server{
		workspace: workspace,
		directory: directory,
		origin:    "http://" + listener.Addr().String(),
		prefix:    "/_pi-roam",
		cancel:    cancel,
		done:      make(chan error, 1),
	}
	if legacy {
		s.prefix = "/_p4"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+s.prefix+"/signed-in", s.check)
	mux.HandleFunc("POST "+s.prefix+"/sign-in/owner/{$}", s.redeem)
	mux.HandleFunc("GET /api/history", s.authorized(s.history))
	mux.HandleFunc("GET /api/models", s.authorized(s.models))
	mux.HandleFunc("GET /api/sessions", s.authorized(s.sessions))
	mux.HandleFunc("POST /api/resume", s.authorized(s.resume))
	mux.HandleFunc("POST /api/new", s.authorized(s.reset))
	mux.HandleFunc("POST /api/prompt", s.authorized(s.prompt))
	mux.Handle("GET /", assets)
	s.http = &http.Server{
		Handler:           s.guard(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	go func() {
		stop := context.AfterFunc(ctx, func() { _ = s.http.Close() })
		defer stop()
		s.done <- s.http.Serve(listener)
	}()
	return s, nil
}

func (s *Server) Close() error {
	s.cancel()
	err := <-s.done
	s.active.Lock()
	defer s.active.Unlock()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *Server) Origin(context.Context) (string, error) { return s.origin, nil }

// OwnerLink is handed directly to the native window, never to an HTTP requester.
func (s *Server) OwnerLink(context.Context) (string, error) {
	s.ownerMu.Lock()
	defer s.ownerMu.Unlock()
	s.owner = rand.Text()
	return s.origin + s.prefix + "/sign-in/owner/#" + s.owner, nil
}

func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().
			Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'; object-src 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		origin := r.Header.Get("Origin")
		if "http://"+r.Host != s.origin || origin != "" && origin != s.origin ||
			r.Method == http.MethodPost && origin != s.origin {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func matches(want, got string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

func (s *Server) authenticated(r *http.Request) bool {
	s.ownerMu.Lock()
	defer s.ownerMu.Unlock()
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && matches(s.token, token)
}

func (s *Server) check(w http.ResponseWriter, r *http.Request) {
	// A real HTML response lets the native bridge evaluate its login check.
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if !s.authenticated(r) {
		w.WriteHeader(http.StatusUnauthorized)
	}
	_, _ = io.WriteString(w, "<!doctype html><title>Pi</title><body></body>")
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst) == nil && errors.Is(dec.Decode(new(any)), io.EOF)
}

func (s *Server) redeem(w http.ResponseWriter, r *http.Request) {
	var body struct{ Token string }
	if !readJSON(w, r, &body) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	s.ownerMu.Lock()
	defer s.ownerMu.Unlock()
	if !matches(s.owner, body.Token) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	s.owner = ""
	s.token = rand.Text()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"token": s.token})
}

func (s *Server) authorized(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authenticated(r) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !s.active.TryLock() {
			w.WriteHeader(http.StatusConflict)
			return
		}
		defer s.active.Unlock()
		if r.Context().Err() != nil {
			return
		}
		fn(w, r)
	}
}
