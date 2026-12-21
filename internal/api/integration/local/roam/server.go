package roam

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Command handles one local request. The arguments are nil when omitted.
// Handlers may run concurrently and should honor cancellation.
type Command func(context.Context, json.RawMessage) (json.RawMessage, error)

// Server serves the control channel of a Pi Roam host. Only commands in
// Commands are exposed. The host owns the HTTP service and its login policy.
type Server struct {
	Protocol Protocol
	Status   func(context.Context) Status
	Commands map[string]Command
}

type endpoint struct {
	net.Listener
	release func()
	prove   func(net.Conn, *bufio.Scanner) bool
}

// Serve owns the channel until cancellation. Use an existing private data
// directory controlled by the OS user. Never modify Commands while serving.
func (s Server) Serve(ctx context.Context, dir string) error {
	if !filepath.IsAbs(dir) || s.Status == nil {
		return errors.New("expected an absolute Pi data directory and status provider")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ep, err := s.Protocol.listenLocal(ctx, dir)
	if err != nil {
		return err
	}
	defer ep.release()
	ctx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer workers.Wait()
	stop := context.AfterFunc(ctx, func() { _ = ep.Close() })
	defer stop()
	defer func() { cancel(); _ = ep.Close() }()

	slots := make(chan struct{}, 32)
	for {
		conn, err := ep.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		select {
		case slots <- struct{}{}:
			workers.Go(func() {
				defer func() { <-slots }()
				s.serveRequest(ctx, ep, conn)
			})
		default:
			_ = conn.Close()
		}
	}
}

func (s Server) serveRequest(ctx context.Context, ep endpoint, conn net.Conn) {
	defer func() { _ = conn.Close() }()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	scan := bufio.NewScanner(conn)
	scan.Buffer(nil, 1<<20)
	if ep.prove != nil && !ep.prove(conn, scan) {
		return
	}
	if !scan.Scan() {
		return
	}
	var req request
	var answer any = map[string]string{"kind": "invalid"}
	if json.Unmarshal(scan.Bytes(), &req) == nil {
		answer = s.answer(ctx, req)
	}
	_ = json.NewEncoder(conn).Encode(answer)
}

func (s Server) answer(ctx context.Context, req request) (answer any) {
	// Plugin errors and panics can contain arguments, local paths or tokens.
	failed := map[string]string{"kind": "failed", "error": "local Pi request failed"}
	defer func() {
		if recover() != nil {
			answer = failed
		}
	}()
	switch req.Kind {
	case "status":
		status := s.Status(ctx)
		if status.PID == 0 {
			status.PID = os.Getpid()
		}
		if status.Workers == nil {
			status.Workers = []int{}
		}
		if status.Kind == "starting" || status.Kind == "running" && status.Port > 0 && status.Port <= 65535 &&
			status.Version != "" && status.StartedAt > 0 {
			return status
		}
		return failed
	case "command":
		if req.Name == "" {
			break
		}
		handle := s.Commands[req.Name]
		if handle == nil {
			return map[string]string{"kind": "unknown", "name": req.Name}
		}
		value, err := handle(ctx, req.Args)
		if err != nil || !json.Valid(value) {
			return failed
		}
		return map[string]any{"kind": "answer", "value": value}
	}
	return map[string]string{"kind": "invalid"}
}
