package extensions

import (
	"context"
	"fmt"
	"io"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

// Loader keeps a module's state from project_trust through session_start.
// Each startup has its own loader. Resource reloads create fresh runtimes.
type Loader struct {
	modules map[string]loadedModule
	Servers *agent.MCPRegistry
}

func NewLoader() Loader {
	return Loader{modules: make(map[string]loadedModule), Servers: new(agent.MCPRegistry)}
}

type loadedModule struct {
	runtime *runtime
	tools   []agent.Tool
}

func (l Loader) module(ctx context.Context, file string) (*runtime, []agent.Tool, error) {
	if cached, ok := l.modules[file]; ok {
		return cached.runtime, cached.tools, nil
	}
	rt, defs, err := loadModule(ctx, file, l.Servers)
	if err == nil && l.modules != nil {
		l.modules[file] = loadedModule{rt, defs}
	}
	return rt, defs, err
}

// Providers gathers registration data from the same module instances that
// receive project_trust and session_start. It never evaluates a module twice.
func (l Loader) Providers(
	ctx context.Context,
	paths []string,
	online bool,
	store CatalogStore,
) ([]catalog.Registration, error) {
	var registrations []catalog.Registration
	for _, path := range paths {
		rt, _, err := l.module(ctx, path)
		if err != nil {
			return nil, fmt.Errorf("load %s: %w", path, err)
		}
		entries, err := rt.registrations(ctx, online, store)
		if err != nil {
			return nil, fmt.Errorf("refresh providers in %s: %w", path, err)
		}
		registrations = append(registrations, entries...)
	}
	return registrations, nil
}

type TrustDecision struct {
	Trusted  string
	Remember bool
}

func (l Loader) ProjectTrust(
	ctx context.Context,
	paths []string,
	cwd, mode string,
	stderr io.Writer,
) (TrustDecision, error) {
	for _, path := range paths {
		rt, _, err := l.module(ctx, path)
		if err != nil {
			return TrustDecision{}, fmt.Errorf("load %s: %w", path, err)
		}
		if !slices.Contains(rt.events, "project_trust") {
			continue
		}
		var decision TrustDecision
		notes, err := rt.call(ctx, object{"type": "project_trust", "mode": mode, "cwd": cwd}, &decision)
		for _, note := range notes {
			_, _ = fmt.Fprintf(stderr, "Extension %q: %s\n", path, note)
		}
		if ctx.Err() != nil {
			return TrustDecision{}, ctx.Err()
		}
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "Extension %q project_trust error: %v\n", path, err)
			continue
		}
		if decision.Trusted == "yes" || decision.Trusted == "no" {
			return decision, nil
		}
	}
	return TrustDecision{}, nil
}
