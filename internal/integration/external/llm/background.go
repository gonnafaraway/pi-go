package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/usecase/metrics"
)

type backgroundStream struct {
	io.ReadCloser
	ctx     context.Context
	client  Client
	path    string
	history []agent.Message
}

// Rejoin the same response once without replaying the POST or resetting the
// decoder. Discard only events whose sequence was already consumed.
func (b *backgroundStream) consume(_ io.Reader, apply func([]byte) error) (failure error) {
	id := ""
	last := -1
	var invalid bool
	next := func(data []byte) error {
		var e struct {
			Seq      *int `json:"sequence_number"`
			Response struct{ ID string }
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return err
		}
		if e.Response.ID != "" {
			if id != "" && id != e.Response.ID {
				return errors.New("background response ID changed")
			}
			id = e.Response.ID
		}
		if e.Seq == nil {
			if last >= 0 {
				return errors.New("missing background sequence number")
			}
			invalid = true
		} else {
			if *e.Seq <= last {
				return nil
			}
			if last >= 0 && *e.Seq != last+1 {
				return errors.New("gap in background response stream")
			}
			last = *e.Seq
		}
		return apply(data)
	}
	err := readEvents(b.ReadCloser, next)
	if err == nil || b.ctx.Err() != nil || invalid || last < 0 || !strings.HasPrefix(id, "resp_") ||
		strings.ContainsAny(id, "./?#%\\") {
		return err
	}
	if !errors.Is(err, io.ErrUnexpectedEOF) && !isDisconnect(err) {
		return err
	}
	if t := metrics.From(b.ctx); t != nil {
		defer func() { t.Recovery(failure == nil) }()
	}
	_ = b.Close()
	endpoint := fmt.Sprintf("%s/%s?stream=true&starting_after=%d", b.path, id, last)
	req, err := http.NewRequestWithContext(b.ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	b.client.setHeaders(req, b.history)
	resp, err := b.client.do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("resume response: HTTP %d", resp.StatusCode)
	}
	return readEvents(resp.Body, next)
}

func isDisconnect(err error) bool {
	var netErr interface{ Timeout() bool }
	return errors.As(err, &netErr)
}
