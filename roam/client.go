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
	ErrStarting = errors.New("local Pi is starting")
	ErrUnproven = errors.New("local Pi server identity could not be verified")
	ErrReply    = errors.New("unexpected local Pi response")
)

type reply struct {
	Kind  string `json:"kind"`
	Port  int    `json:"port"`
	Value string `json:"value"`
}

func (c Client) ask(parent context.Context, request string) (reply, error) {
	if !filepath.IsAbs(c.Dir) {
		return reply{}, errors.New("expected an absolute Pi data directory")
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		conn, err := dial(ctx, c.Dir)
		if err != nil {
			return reply{}, err
		}
		answer, err := exchange(ctx, conn, c.Dir, request)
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

func exchange(ctx context.Context, conn net.Conn, dir, request string) (reply, error) {
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	scan := bufio.NewScanner(conn)
	scan.Buffer(nil, 1<<20)
	if err := verify(dir, conn, scan); err != nil {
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
	if answer.Kind == "starting" {
		return reply{}, ErrStarting
	}
	return answer, nil
}

func (c Client) Origin(ctx context.Context) (string, error) {
	status, err := c.ask(ctx, `{"kind":"status"}`)
	if err != nil {
		return "", err
	}
	if status.Kind != "running" || status.Port < 1 || status.Port > 65535 {
		return "", ErrReply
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
	answer, err := c.ask(ctx, `{"kind":"command","name":"owner-link"}`)
	if err != nil {
		return "", err
	}
	if answer.Kind != "answer" || !validOwnerLink(origin, answer.Value) {
		return "", ErrReply
	}
	return answer.Value, nil
}

func validOwnerLink(origin, value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.User != nil || u.Scheme+"://"+u.Host != origin || u.Fragment == "" || u.RawQuery != "" ||
		u.RawPath != "" {
		return false
	}
	return u.Path == "/_pi-roam/sign-in/owner/" || u.Path == "/_p4/sign-in/owner/"
}
