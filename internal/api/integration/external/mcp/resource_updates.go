package mcp

import (
	"errors"
	"strings"
)

type subscriptionFilter struct {
	Changes
	URIs []string `json:"resourceSubscriptions,omitempty"`
}

func uniqueURIs(uris []string) ([]string, error) {
	var result []string
	seen := make(map[string]bool, len(uris))
	for _, uri := range uris {
		if strings.TrimSpace(uri) == "" {
			return nil, errors.New("empty MCP resource URI")
		}
		if !seen[uri] {
			result = append(result, uri)
			seen[uri] = true
		}
	}
	return result, nil
}

func (q *changeQueue) acceptedURIs(uris []string) map[string]bool {
	if len(uris) == 0 || len(q.uris) == 0 {
		return nil
	}
	accepted := make(map[string]bool, len(q.uris))
	for _, uri := range q.uris {
		accepted[uri] = false
	}
	for _, uri := range uris {
		if _, ok := accepted[uri]; ok {
			accepted[uri] = true
		}
	}
	for uri, ok := range accepted {
		if !ok {
			delete(accepted, uri)
		}
	}
	return accepted
}

// Keep one bounded batch in request order. Published slices belong to the
// caller, so they must never share storage with the subscription filter.
func (q *changeQueue) publishResources(changed map[string]bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var previous []string
	select {
	case previous = <-q.resources:
	default:
	}
	dirty := make(map[string]bool, len(previous))
	for _, uri := range previous {
		dirty[uri] = true
	}
	var batch []string
	for _, uri := range q.uris {
		if changed[uri] || dirty[uri] {
			batch = append(batch, uri)
		}
	}
	if len(batch) > 0 {
		q.resources <- batch
	}
}
