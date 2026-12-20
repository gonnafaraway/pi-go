package rpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
)

const maxCommandBytes = 16 << 20

// One scanner owns stdin. A session hook may wait for a UI response while
// processing an idle command. Queue intervening commands for the main loop.
// An expired dialog leaves at most one read outstanding for the next command.
type commandInput struct {
	scanner *bufio.Scanner
	active  chan bool
	queued  [][]byte
	size    int
	err     error
	ended   bool
}

func newCommandInput(in io.Reader) *commandInput {
	scan := bufio.NewScanner(in)
	scan.Buffer(nil, maxCommandBytes)
	return &commandInput{scanner: scan}
}

func (in *commandInput) scan(ctx context.Context, dialog bool) ([]byte, bool) {
	if in.ended || ctx.Err() != nil {
		return nil, false
	}
	if dialog && in.active == nil {
		result := make(chan bool, 1)
		in.active = result
		go func() { result <- in.scanner.Scan() }()
	}
	var ok bool
	if in.active == nil {
		ok = in.scanner.Scan()
	} else {
		select {
		case <-ctx.Done():
			return nil, false
		case ok = <-in.active:
			in.active = nil
		}
	}
	if !ok {
		in.err = in.scanner.Err()
		in.ended = true
		return nil, false
	}
	return in.scanner.Bytes(), true
}

func (in *commandInput) next(ctx context.Context) ([]byte, bool) {
	if ctx.Err() != nil {
		return nil, false
	}
	if len(in.queued) != 0 {
		data := in.queued[0]
		in.queued[0] = nil
		in.queued = in.queued[1:]
		in.size -= len(data)
		return data, true
	}
	return in.scan(ctx, false)
}

func (in *commandInput) dialog(ctx context.Context, id, method string) any {
	for in.size < maxCommandBytes && len(in.queued) < 1024 {
		data, ok := in.scan(ctx, true)
		if !ok {
			return nil
		}
		var reply request
		if json.Unmarshal(data, &reply) == nil && reply.Type == "extension_ui_response" {
			if reply.ID == id {
				return dialogResult(method, reply)
			}
			continue
		}
		in.queued = append(in.queued, bytes.Clone(data))
		in.size += len(data)
		if reply.Type == "abort" {
			return nil
		}
	}
	return nil
}
