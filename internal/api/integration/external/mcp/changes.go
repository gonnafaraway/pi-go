package mcp

import "sync"

// Changes identifies catalogs that need to be listed again.
type Changes struct {
	Tools     bool `json:"toolsListChanged,omitempty"`
	Prompts   bool `json:"promptsListChanged,omitempty"`
	Resources bool `json:"resourcesListChanged,omitempty"`
}

func (c Changes) intersect(other Changes) Changes {
	return Changes{
		Tools:     c.Tools && other.Tools,
		Resources: c.Resources && other.Resources,
		Prompts:   c.Prompts && other.Prompts,
	}
}

func changeFor(method string) Changes {
	switch method {
	case "notifications/tools/list_changed":
		return Changes{Tools: true}
	case "notifications/resources/list_changed":
		return Changes{Resources: true}
	case "notifications/prompts/list_changed":
		return Changes{Prompts: true}
	default:
		return Changes{}
	}
}

type changeQueue struct {
	want      Changes
	mu        sync.Mutex
	updates   chan Changes
	uris      []string
	resources chan []string
}

// Coalesce unread events without blocking the transport's only reader.
func (q *changeQueue) publish(changes Changes) {
	changes = changes.intersect(q.want)
	if changes == (Changes{}) {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	select {
	case old := <-q.updates:
		changes.Tools = changes.Tools || old.Tools
		changes.Resources = changes.Resources || old.Resources
		changes.Prompts = changes.Prompts || old.Prompts
	default:
	}
	q.updates <- changes
}

func (p *server) requestedChanges() Changes {
	if p.events != nil {
		return p.events.want
	}
	return Changes{Tools: true}
}

func (p *server) notify(changes Changes) {
	if p.events != nil {
		p.events.publish(changes)
		return
	}
	if changes.Tools {
		p.invalidate()
	}
}
