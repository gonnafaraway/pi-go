package attachment

import (
	"sync/atomic"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// Policy is shared by clipboard reads, command inputs and the read tool.
// Provider-specific limits are enforced separately when building a request.
type Policy struct {
	keepOriginal atomic.Bool
}

func (p *Policy) AutoResize() bool { return p == nil || !p.keepOriginal.Load() }

func (p *Policy) SetAutoResize(enabled bool) { p.keepOriginal.Store(!enabled) }

func (p *Policy) Prepare(data []byte, mime string) (agent.Block, string, error) {
	if p.AutoResize() {
		return Prepare(data, mime)
	}
	if _, err := dimensions(data, mime); err != nil {
		return agent.Block{}, "", err
	}
	return imageBlock(data, mime), "", nil
}
