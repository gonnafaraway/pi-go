package coding

import (
	"context"
	"io"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/integration/local/extensions"
	"github.com/gonnafaraway/pi-go/internal/service/resources"
)

// Preserve the unexpanded arguments for resource reloads.
type packageInputs struct {
	extensions      []string
	prompts, skills string
}

func registerProviders(ctx context.Context, o *config.Options, w io.Writer, loader extensions.Loader) error {
	if err := loadPackages(ctx, o, w); err != nil {
		return err
	}
	entries, err := loader.Providers(ctx, o.Extensions, !o.Offline, o.Registry.Remote)
	if err != nil {
		return err
	}
	if err := o.Registry.RegisterProviders(entries); err != nil {
		return err
	}
	return o.Registry.RegisterVirtualModels(loader.VirtualModels(o.Extensions))
}

func loadPackages(ctx context.Context, o *config.Options, w io.Writer) error {
	input := resources.PackageOptions{
		AgentDir: o.AgentDir, ResourceDirs: o.ResourceDirs, Extensions: o.Extensions, ThemePaths: o.ThemePaths,
		Prompts: o.Prompts, Skills: o.Skills, Offline: o.Offline, NoExtensions: o.NoExtensions,
		NoPrompts: o.NoPrompts, NoSkills: o.NoSkills, NoThemes: o.NoThemes,
	}
	if err := resources.LoadPackages(ctx, &input, w); err != nil {
		return err
	}
	o.DisabledBuiltins = input.DisabledBuiltins
	o.ExtensionPackages = input.ExtensionPackages
	o.Extensions, o.ThemeFiles = input.Extensions, input.ThemeFiles
	o.Prompts, o.Skills = input.Prompts, input.Skills
	return nil
}
