package llm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gorilla/websocket"
)

var (
	errPreviousResponse = errors.New("previous Codex response not found")
	errConnectionLimit  = errors.New("codex websocket connection limit reached")
)

// socketEvents exposes each JSON WebSocket frame as one data record to the
// existing Responses decoder. Read only on demand so no goroutine can consume
// the following turn or race a canceled request on a reused connection.
type socketEvents struct {
	conn    *websocket.Conn
	pending bytes.Buffer
	started bool
	idle    time.Duration
}

func (s *socketEvents) Read(p []byte) (int, error) {
	if s.pending.Len() == 0 {
		if s.idle > 0 {
			if err := s.conn.SetReadDeadline(time.Now().Add(s.idle)); err != nil {
				return 0, err
			}
		}
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			return 0, err
		}
		if err = s.accept(data); err != nil {
			return 0, err
		}
	}
	return s.pending.Read(p)
}

func (s *socketEvents) accept(data []byte) error {
	var event struct {
		Type  string `json:"type"`
		Code  string `json:"code"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
		Response struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		} `json:"response"`
	}
	if err := json.Unmarshal(data, &event); err != nil {
		return err
	}
	if event.Type == "" {
		return errors.New("codex websocket event has no type")
	}
	if event.Type == "error" || event.Type == "response.failed" {
		code := event.Code
		if code == "" {
			code = event.Error.Code
		}
		if code == "" {
			code = event.Response.Error.Code
		}
		switch code {
		case "previous_response_not_found":
			return errPreviousResponse
		case "websocket_connection_limit_reached":
			return errConnectionLimit
		}
		if code != "" {
			return fmt.Errorf("codex websocket request failed: %.120s", code)
		}
	}
	s.started = true
	s.pending.WriteString("data: ")
	if err := json.Compact(&s.pending, data); err != nil {
		return err
	}
	s.pending.WriteString("\n\n")
	return nil
}
