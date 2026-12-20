package chat

import (
	"encoding/json"
	"fmt"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// SetInitialSystem enables a Pi journal checkpoint on the first accepted
// prompt. An empty session stays empty until a user message is accepted.
func (c *Chat) SetInitialSystem(prompt func() string) { c.initialSystem = prompt }

func (c *Chat) recordInitialSystem(emit func(agent.Event)) error {
	if c.initialSystem == nil || len(c.history) != 0 {
		return nil
	}
	sections, err := json.Marshal(map[string]string{"preamble": c.initialSystem()})
	if err != nil {
		return err
	}
	fields := &agent.SystemFields{Sections: sections}
	for _, tool := range c.ToolDefinitions() {
		raw, err := json.Marshal(tool)
		if err != nil {
			return fmt.Errorf("save definition for %q: %w", tool.Name, err)
		}
		fields.ToolsAdded = append(fields.ToolsAdded, raw)
	}
	return c.record(agent.Message{Role: "system", Content: []agent.Block{}, SystemFields: fields}, emit)
}
