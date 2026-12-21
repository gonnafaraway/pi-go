package coding

import (
	"context"
	"io"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/integration/local/extensions"
)

func projectTrust(
	ctx context.Context,
	stderr io.Writer,
	ask func(string) bool,
	loader extensions.Loader,
	ui agent.ExtensionUI,
) *config.TrustPolicy {
	policy := &config.TrustPolicy{Ask: ask}
	policy.Evaluate = func(o config.Options, cwd string) (*bool, error) {
		// Project packages and extensions must not be able to approve themselves.
		o.ResourceDirs = []string{o.AgentDir}
		o.NoThemes = true
		o.ThemePaths = nil
		if err := loadPackages(ctx, &o, stderr); err != nil {
			return nil, err
		}
		mode := o.Mode
		if mode == "text" {
			mode = "tui"
			if o.Print || ask == nil {
				mode = "print"
			}
		}
		trustCtx := ctx
		if mode == "tui" && ui != nil {
			trustCtx = agent.WithExtensionUI(ctx, ui)
		}
		decision, err := loader.ProjectTrust(trustCtx, o.Extensions, cwd, mode, stderr)
		if err != nil || decision.Trusted == "" {
			return nil, err
		}
		trusted := decision.Trusted == "yes"
		if decision.Remember {
			action := "deny"
			if trusted {
				action = "allow"
			}
			if _, err = config.TrustCommand(ctx, o.AgentDir, action); err != nil {
				return nil, err
			}
		}
		return &trusted, nil
	}
	return policy
}
