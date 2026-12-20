package tui

import (
	"fmt"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/packages"
)

func (s *screen) showExtensionUpdates() {
	if len(s.options.ExtensionPackages) == 0 || s.options.Resume || len(s.chat.History()) != 0 {
		return
	}
	updates, err := packages.ExtensionUpdates(s.ctx, s.options.AgentDir, s.options.ExtensionPackages)
	if err != nil {
		s.note("Could not check extension updates: " + err.Error())
		return
	}
	if len(updates) == 0 {
		return
	}
	if s.options.CollapseChangelog {
		var lines []string
		for _, u := range updates {
			lines = append(lines, fmt.Sprintf("Updated %s to v%s.", u.Name, u.Version))
		}
		s.note(strings.Join(lines, "\n"))
		return
	}
	s.transcript.WriteString("\nExtension Updates\n\n")
	for _, u := range updates {
		s.transcript.WriteString(s.colors.markdown(safe(u.Markdown)) + "\n\n")
	}
	s.refresh(true)
}
