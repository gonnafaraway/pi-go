package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"sync/atomic"
)

// One reader owns stdout for the process lifetime, including the idle time
// between calls. stdioSlot still serializes the request/response exchanges.
type stdioStream struct {
	handlers     sync.WaitGroup
	stateless    atomic.Bool
	subscription atomic.Pointer[listSubscription]
	out          io.ReadCloser
	messages     chan response
	done         chan struct{}
	stop         context.CancelFunc
	writeMu      sync.Mutex
	err          error
}

func (p *server) startStream(ctx context.Context, out io.ReadCloser) {
	ctx, stop := context.WithCancel(ctx)
	stream := &stdioStream{out: out, messages: make(chan response), done: make(chan struct{}), stop: stop}
	stream.stateless.Store(p.stateless)
	p.stream = stream
	go func() {
		defer close(stream.done)
		defer close(stream.messages)
		stream.err = p.scan(ctx)
		stop()
		stream.handlers.Wait()
	}()
}

func (p *server) writeMessage(v any) error {
	p.stream.writeMu.Lock()
	defer p.stream.writeMu.Unlock()
	return json.NewEncoder(p.in).Encode(v)
}

func (p *server) scan(ctx context.Context) error {
	scanner := bufio.NewScanner(p.stream.out)
	scanner.Buffer(nil, 16<<20)
	for scanner.Scan() {
		var msg response
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			return err
		}
		switch {
		case p.stream.routeSubscription(msg):
			continue
		case msg.ID == nil && msg.Method == "notifications/cancelled":
			p.incoming.cancel(msg.Params)
		case msg.ID != nil && msg.Method != "" && p.callbacks.requests[msg.Method] != nil:
			if err := p.startIncoming(
				ctx,
				msg,
				&p.stream.handlers,
				func(error) { _ = p.cmd.Process.Kill() },
			); err != nil {
				return err
			}
		case msg.Method != "" && msg.ID != nil:
			if err := p.writeMessage(p.answer(ctx, msg)); err != nil {
				return err
			}
		case msg.ID == nil && !p.stream.stateless.Load() && changeFor(msg.Method) != (Changes{}):
			p.notify(changeFor(msg.Method))
		case msg.ID == nil && msg.Method != "notifications/progress":
			continue
		default:
			select {
			case p.stream.messages <- msg:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	return errors.Join(io.ErrUnexpectedEOF, scanner.Err())
}

func (p *server) sendStdio(ctx context.Context, call *request, dst any) error {
	stop := context.AfterFunc(ctx, func() { _ = p.cmd.Process.Kill() })
	defer stop()
	if err := p.writeMessage(call); err != nil {
		return err
	}
	for {
		select {
		case msg, ok := <-p.stream.messages:
			if !ok {
				return p.stream.err
			}
			if done, err := call.accept(ctx, msg, dst); done || err != nil {
				return err
			}
		case <-ctx.Done():
			_ = p.cmd.Process.Kill()
			return ctx.Err()
		}
	}
}
