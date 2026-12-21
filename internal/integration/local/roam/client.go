package roam

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"path/filepath"
	"time"
)

var (
	ErrUnknownCommand = errors.New("unknown local Pi command")
	ErrCommandFailed  = errors.New("local Pi command failed")
	ErrStarting       = errors.New("local Pi is starting")
	ErrUnproven       = errors.New("local Pi server identity could not be verified")
	ErrReply          = errors.New("unexpected local Pi response")
)

// Status describes the starting or running Pi Roam process. Timestamps are
// Unix milliseconds. Older servers can omit the plugin health fields.
type Status struct {
	Kind         string        `json:"kind"`
	PID          int           `json:"pid"`
	Workers      []int         `json:"workers"`
	Step         string        `json:"step,omitempty"`
	Port         int           `json:"port,omitempty"`
	Version      string        `json:"version,omitempty"`
	StartedAt    int64         `json:"startedAt,omitempty"`
	Applying     *ApplyStatus  `json:"applying,omitempty"`
	FailedStarts []FailedStart `json:"failedStarts,omitempty"`
	Failing      []string      `json:"failing,omitempty"`
}

type ApplyStatus struct {
	On    string `json:"on"`
	Since int64  `json:"since"`
}

type FailedStart struct {
	At   int64  `json:"at"`
	Exit string `json:"exit"`
}

type reply struct {
	Status
	Value json.RawMessage `json:"value"`
}

type request struct {
	Kind string          `json:"kind"`
	Name string          `json:"name,omitempty"`
	Args json.RawMessage `json:"args,omitempty"`
}

func (c Client) ask(parent context.Context, request string) (reply, error) {
	if !filepath.IsAbs(c.Dir) {
		return reply{}, errors.New("expected an absolute Pi data directory")
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		conn, err := c.Protocol.dial(ctx, c.Dir)
		if err != nil {
			return reply{}, err
		}
		answer, err := c.Protocol.exchange(ctx, conn, c.Dir, request)
		if ctx.Err() != nil {
			return reply{}, ctx.Err()
		}
		if !errors.Is(err, ErrUnproven) {
			return answer, err
		}
		// A restart can replace the key between reading it and connecting.
	}
	return reply{}, ErrUnproven
}

func (p Protocol) exchange(ctx context.Context, conn net.Conn, dir, request string) (reply, error) {
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	scan := bufio.NewScanner(conn)
	scan.Buffer(nil, 1<<20)
	if err := p.verify(dir, conn, scan); err != nil {
		return reply{}, err
	}
	if _, err := io.WriteString(conn, request+"\n"); err != nil {
		return reply{}, err
	}
	var answer reply
	if !scan.Scan() {
		if err := scan.Err(); err != nil {
			return reply{}, err
		}
		return reply{}, io.ErrUnexpectedEOF
	}
	if json.Unmarshal(scan.Bytes(), &answer) != nil {
		return reply{}, ErrReply
	}
	return answer, nil
}

// Status includes the startup step before a port is available.
func (c Client) Status(ctx context.Context) (Status, error) {
	result, err := c.ask(ctx, `{"kind":"status"}`)
	if err != nil {
		return Status{}, err
	}
	switch result.Kind {
	case "starting":
	case "running":
		if result.Port < 1 || result.Port > 65535 {
			return Status{}, ErrReply
		}
	default:
		return Status{}, ErrReply
	}
	return result.Status, nil
}

// Command runs a local plugin command once. A nil argument omits args.
// The server's error text can contain sensitive data and is never echoed.
func (c Client) Command(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
	if name == "" {
		return nil, errors.New("missing local Pi command name")
	}
	data, err := json.Marshal(request{Kind: "command", Name: name, Args: args})
	if err != nil {
		return nil, errors.New("invalid local Pi command arguments")
	}
	answer, err := c.ask(ctx, string(data))
	if err != nil {
		return nil, err
	}
	switch answer.Kind {
	case "starting":
		return nil, ErrStarting
	case "failed":
		return nil, ErrCommandFailed
	case "unknown":
		return nil, ErrUnknownCommand
	case "answer":
		if answer.Value != nil {
			return answer.Value, nil
		}
	}
	return nil, ErrReply
}

func (c Client) Origin(ctx context.Context) (string, error) {
	status, err := c.Status(ctx)
	if err != nil {
		return "", err
	}
	if status.Kind == "starting" {
		return "", ErrStarting
	}
	return fmt.Sprintf("http://127.0.0.1:%d", status.Port), nil
}

// OwnerLink returns a sensitive, single-use URL. Navigate to it in a private
// web view. Do not log it or put it in a command line.
func (c Client) OwnerLink(ctx context.Context) (string, error) {
	origin, err := c.Origin(ctx)
	if err != nil {
		return "", err
	}
	raw, err := c.Command(ctx, "owner-link", nil)
	if err != nil {
		return "", err
	}
	var link string
	if json.Unmarshal(raw, &link) != nil || !validOwnerLink(origin, link) {
		return "", ErrReply
	}
	return link, nil
}

func validOwnerLink(origin, value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.User != nil || u.Scheme+"://"+u.Host != origin || u.Fragment == "" || u.RawQuery != "" ||
		u.RawPath != "" {
		return false
	}
	return u.Path == "/_pi-roam/sign-in/owner/" || u.Path == "/_p4/sign-in/owner/"
}
