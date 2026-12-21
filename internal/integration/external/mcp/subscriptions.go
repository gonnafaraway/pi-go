package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

var errSubscriptionDeclined = errors.New("MCP server declined list notifications")

// An acknowledged subscription has no idle deadline. Ordinary requests keep
// their own timers and never share the long-lived subscription's response.
type listSubscription struct {
	accepted     Changes
	uris         map[string]bool
	id           int64
	peer         *server
	reopened     bool
	acknowledged bool
	done         chan error
}

func (p *server) watchChanges(ctx context.Context) {
	if !p.stateless {
		if p.remote != nil {
			p.watchHTTP(ctx)
		}
		return
	}
	delays := []time.Duration{time.Second, 5 * time.Second, 30 * time.Second}
	ends := 0
	for opened := 0; ctx.Err() == nil; opened++ {
		start := time.Now()
		err := p.listen(ctx, opened > 0)
		if errors.Is(err, errSubscriptionDeclined) || ctx.Err() != nil {
			return
		}
		if time.Since(start) > delays[len(delays)-1] {
			ends = 0
		}
		if ends >= len(delays) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delays[ends]):
		}
		ends++
	}
}

func (p *server) listen(ctx context.Context, reopened bool) error {
	filter := subscriptionFilter{Changes: p.requestedChanges()}
	if p.events != nil {
		filter.URIs = p.events.uris
	}
	call := p.newRequest("subscriptions/listen", object{"notifications": filter})
	sub := &listSubscription{id: call.ID, peer: p, reopened: reopened, done: make(chan error, 1)}
	call.subscription = sub
	if p.remote != nil {
		return p.remote.send(ctx, call, nil)
	}
	// The stream reader routes this id separately so a subscription does
	// not reserve the single stdio slot needed by tools/list and tools/call.
	p.stream.subscription.Store(sub)
	defer p.stream.subscription.Store(nil)
	stop := context.AfterFunc(ctx, func() { _ = p.cmd.Process.Kill() })
	defer stop()
	if err := p.writeMessage(call); err != nil {
		return err
	}
	select {
	case err := <-sub.done:
		return err
	case <-p.stream.done:
		return p.stream.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// receive is called by the one reader of this stream. It distinguishes its
// own terminal response from unrelated tool results on the same connection.
func (s *listSubscription) receive(msg response) (bool, error) {
	if msg.ID != nil {
		return msg.Method == "" && matchesID(msg.ID, s.id), nil
	}
	var params struct {
		Meta struct {
			ID json.RawMessage `json:"io.modelcontextprotocol/subscriptionId"`
		} `json:"_meta"`
		Notifications subscriptionFilter
		URI           string
		RequestID     json.RawMessage
	}
	if len(msg.Params) > 0 && json.Unmarshal(msg.Params, &params) != nil {
		return true, errors.New("malformed subscription parameters")
	}
	if msg.Method == "notifications/cancelled" {
		return matchesID(params.RequestID, s.id), nil
	}
	if !matchesID(params.Meta.ID, s.id) {
		return false, nil
	}
	switch msg.Method {
	case "notifications/subscriptions/acknowledged":
		if s.acknowledged {
			return false, nil
		}
		s.accepted = s.peer.requestedChanges().intersect(params.Notifications.Changes)
		if q := s.peer.events; q != nil {
			s.uris = q.acceptedURIs(params.Notifications.URIs)
		}
		if s.accepted == (Changes{}) && len(s.uris) == 0 {
			return true, errSubscriptionDeclined
		}
		s.acknowledged = true
		if s.reopened {
			s.peer.notify(s.accepted)
			if len(s.uris) > 0 {
				s.peer.events.publishResources(s.uris)
			}
		}
	case "notifications/resources/updated":
		if s.acknowledged && s.uris[params.URI] {
			s.peer.events.publishResources(map[string]bool{params.URI: true})
		}
	default:
		if s.acknowledged {
			s.peer.notify(s.accepted.intersect(changeFor(msg.Method)))
		}
	}
	return false, nil
}

func (stream *stdioStream) routeSubscription(msg response) bool {
	sub := stream.subscription.Load()
	if sub == nil {
		return false
	}
	if msg.ID != nil && (msg.Method != "" || !matchesID(msg.ID, sub.id)) {
		return false
	}
	if msg.ID == nil {
		switch msg.Method {
		case "notifications/cancelled",
			"notifications/subscriptions/acknowledged",
			"notifications/tools/list_changed",
			"notifications/prompts/list_changed",
			"notifications/resources/list_changed",
			"notifications/resources/updated":
		default:
			return false
		}
	}
	done, err := sub.receive(msg)
	if done {
		select {
		case sub.done <- err:
		default:
		}
	}
	return true
}
