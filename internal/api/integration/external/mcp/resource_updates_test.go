package mcp

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestStdioCoalescesOnlyAcceptedURIs(t *testing.T) {
	q := &changeQueue{uris: []string{"test://one", "test://two"}, resources: make(chan []string, 1)}
	p := &server{events: q}
	stream := new(stdioStream)
	stream.subscription.Store(&listSubscription{peer: p, id: 7, done: make(chan error, 1)})
	send := func(method string, params object) {
		t.Helper()
		params["_meta"] = object{"io.modelcontextprotocol/subscriptionId": 7}
		data, err := json.Marshal(params)
		if err != nil || !stream.routeSubscription(response{Method: "notifications/" + method, Params: data}) {
			t.Fatal(method, err)
		}
	}
	send("subscriptions/acknowledged", object{"notifications": object{"resourceSubscriptions": q.uris}})
	for _, uri := range []string{"test://two", "test://one", "test://two", "test://extra"} {
		send("resources/updated", object{"uri": uri})
	}
	select {
	case got := <-q.resources:
		if !slices.Equal(got, q.uris) {
			t.Fatal(got)
		}
		got[0] = "caller"
		if q.uris[0] != "test://one" {
			t.Fatal("subscription mutated")
		}
	default:
		t.Fatal("no updates")
	}
}
