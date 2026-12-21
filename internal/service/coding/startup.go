package coding

import (
	"context"
	"fmt"
	"io"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/integration/local/extensions"
	"github.com/gonnafaraway/pi-go/internal/integration/local/packages"
)

// Startup keeps project trust, provider registration and loading on one extension loader.
type Startup struct {
	loader extensions.Loader
	inputs packageInputs
}

func NewStartup() *Startup { return &Startup{loader: newExtensionLoader()} }

func (s *Startup) Parse(
	ctx context.Context,
	argv []string,
	stderr io.Writer,
	ask func(string) bool,
	ui agent.ExtensionUI,
) (config.Options, error) {
	register := func(o *config.Options) error {
		s.inputs = packageInputs{extensions: o.Extensions, prompts: o.Prompts, skills: o.Skills}
		if err := registerProviders(ctx, o, stderr, s.loader); err != nil {
			return err
		}
		if err := o.DiscoverRadius(ctx); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			_, _ = fmt.Fprintln(stderr, "Model catalog:", err)
		}
		return nil
	}
	return config.ParseWithProviders(
		argv,
		stderr,
		projectTrust(ctx, stderr, ask, s.loader, ui),
		register,
	)
}

func (s *Startup) Prepare(ctx context.Context, o config.Options, stderr io.Writer, fullscreen bool) (*Runtime, error) {
	inputs := s.inputs
	missingKey := requiresLogin(
		o.Registry,
		o.Provider,
		o.BaseURL,
		o.Key,
		o.Token != nil || o.Bedrock.UseCredentialChain,
	) &&
		(!o.FixedEndpoint || o.BaseURL == config.Providers()[o.Provider].URL)
	if missingKey {
		if !fullscreen {
			return nil, fmt.Errorf("set %s or use --api-key", config.Providers()[o.Provider].Key)
		}
		o.Token = loginRequired
	}
	runtime := &Runtime{ctx: ctx, base: o, stderr: stderr, interactive: fullscreen}
	runtime.base.Extensions, runtime.base.Prompts, runtime.base.Skills = inputs.extensions, inputs.prompts, inputs.skills
	if err := runtime.loadPrepared(ctx, o, s.loader); err != nil {
		return nil, err
	}

	return runtime, nil
}

func (s *Startup) ModelRegistry(ctx context.Context, o config.Options, stderr io.Writer) (config.Registry, error) {
	dir, err := packages.AgentDir(o.AgentDir)
	if err != nil {
		return config.Registry{}, err
	}
	registry, err := config.LoadRegistry(dir)
	if err != nil {
		return config.Registry{}, err
	}
	if len(o.Extensions) > 0 {
		o.AgentDir = dir
		o.ResourceDirs = []string{dir}
		o.Registry = registry
		if err := registerProviders(ctx, &o, stderr, s.loader); err != nil {
			return config.Registry{}, err
		}
		registry = o.Registry
	}
	if !o.Offline {
		if err := registry.RefreshModels(ctx); err != nil {
			_, _ = fmt.Fprintln(stderr, "Model catalog:", err)
		}
	}
	return registry, nil
}
