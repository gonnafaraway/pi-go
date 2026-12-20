package packages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/repository/preferences"
)

type settings struct {
	path    string
	raw     map[string]json.RawMessage
	entries []json.RawMessage
}

func read(dir string) (settings, error) {
	cfg := settings{path: filepath.Join(dir, "settings.json"), raw: make(map[string]json.RawMessage)}
	data, err := os.ReadFile(cfg.path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err = json.Unmarshal(data, &cfg.raw); err != nil {
		return cfg, err
	}
	if cfg.raw == nil {
		return cfg, errors.New("expected a settings object")
	}
	if v := cfg.raw["packages"]; v != nil {
		err = json.Unmarshal(v, &cfg.entries)
	}
	return cfg, err
}

type entry struct {
	declaration
	src source
}

func decode(dir string, raw json.RawMessage) (entry, error) {
	var d declaration
	if err := json.Unmarshal(raw, &d); err != nil {
		return entry{}, err
	}
	s, err := parse(dir, d.Source)
	return entry{d, s}, err
}

func AgentDir(explicit string) (string, error) {
	if explicit != "" {
		return filepath.Abs(explicit)
	}
	if dir := os.Getenv("PI_CODING_AGENT_DIR"); dir != "" {
		return filepath.Abs(dir)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".pi", "agent"), nil
}

// Command handles package subcommands before the model or any project code starts.
func Command(ctx context.Context, args []string, out io.Writer) (bool, error) {
	if len(args) == 0 || !slices.Contains([]string{"install", "remove", "uninstall", "list", "update"}, args[0]) {
		return false, nil
	}
	return true, manage(ctx, args, out)
}

func manage(ctx context.Context, args []string, out io.Writer) error {
	var dir, target string
	local, all, offline := false, false, os.Getenv("PI_OFFLINE") == "1"
	for i := 1; i < len(args); i++ {
		switch arg := args[i]; arg {
		case "-l", "--local":
			local = true
		case "--extensions":
			all = true
		case "--offline":
			offline = true
		case "--agent-dir":
			i++
			if i >= len(args) {
				return errors.New("missing --agent-dir value")
			}
			dir = args[i]
		default:
			if strings.HasPrefix(arg, "-") || target != "" {
				return fmt.Errorf("unexpected package argument %q", arg)
			}
			target = arg
		}
	}
	base, err := AgentDir(dir)
	if err != nil {
		return err
	}
	if local {
		base = ".pi"
	}
	action := args[0]
	if action == "list" {
		dirs := []string{base}
		if !local {
			dirs = append(dirs, ".pi")
		}
		for _, root := range dirs {
			cfg, err := read(root)
			if err != nil {
				return err
			}
			for _, raw := range cfg.entries {
				e, err := decode(root, raw)
				if err != nil {
					return err
				}
				if _, err = fmt.Fprintf(out, "%s\t%s\n", root, e.Source); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if all && target != "" {
		return errors.New("choose one source or --extensions")
	}
	if target == "" && (action != "update" || !all) {
		return fmt.Errorf("%s requires a package source or update --extensions", action)
	}
	cfg, err := read(base)
	if err != nil {
		return err
	}
	var wanted source
	if target != "" {
		wanted, err = parse(".", target)
		if err != nil {
			return err
		}
	}
	found := false
	var previous json.RawMessage
	var removed []entry
	kept := make([]json.RawMessage, 0, len(cfg.entries))
	for _, raw := range cfg.entries {
		e, err := decode(base, raw)
		if err != nil {
			return err
		}
		if e.src.key != wanted.key && e.Source != target && !all {
			kept = append(kept, raw)
			continue
		}
		found = true
		previous = raw
		if action == "remove" || action == "uninstall" {
			removed = append(removed, e)
		}
		if action == "update" {
			root, err := e.src.resolve(ctx, base, true, offline)
			if err != nil {
				return err
			}
			if _, err = discover(root, e.declaration); err != nil {
				return err
			}
			_, _ = fmt.Fprintln(out, "Updated", e.Source)
		}
	}
	if all && action != "update" {
		return errors.New("--extensions applies only to update")
	}
	if action == "install" {
		root, err := wanted.resolve(ctx, base, false, offline)
		if err != nil {
			return err
		}
		if _, err = discover(root, declaration{}); err != nil {
			return err
		}
		if wanted.kind == "local" {
			target = wanted.spec
		}
		raw, err := json.Marshal(target)
		if len(previous) > 0 && previous[0] == '{' {
			var fields map[string]json.RawMessage
			if err = json.Unmarshal(previous, &fields); err != nil {
				return err
			}
			fields["source"] = raw
			raw, err = json.Marshal(fields)
		}
		if err != nil {
			return err
		}
		kept = append(kept, raw)
	} else if !found && !all {
		return fmt.Errorf("package %q is not configured", target)
	}
	if action == "update" {
		return nil
	}
	for _, e := range removed {
		if err := e.src.removeCache(ctx, base); err != nil {
			return fmt.Errorf("remove %s: %w", e.Source, err)
		}
	}
	cfg.entries = kept
	if err = preferences.Set(ctx, filepath.Dir(cfg.path), "packages", cfg.entries); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, action, target)
	return err
}

func (r *Resources) merge(other Resources) {
	r.Extensions = append(r.Extensions, other.Extensions...)
	r.ExtensionPackages = append(r.ExtensionPackages, other.ExtensionPackages...)
	r.Prompts = append(r.Prompts, other.Prompts...)
	r.Themes = append(r.Themes, other.Themes...)
	r.Skills = append(r.Skills, other.Skills...)
}

// Load resolves only scopes approved by the caller. A broken package cannot
// prevent remaining resources from being discovered.
func Load(ctx context.Context, dirs, explicit []string, offline bool, w io.Writer) (Resources, error) {
	r, err := configured(ctx, dirs, offline, w)
	if err != nil || len(explicit) == 0 {
		return r, err
	}
	if len(dirs) == 0 {
		return r, errors.New("missing package directory")
	}
	extra, err := Explicit(ctx, dirs[0], explicit, offline)
	r.merge(extra)
	return r, err
}

func configured(ctx context.Context, dirs []string, offline bool, w io.Writer) (Resources, error) {
	type scoped struct {
		entry
		dir string
	}
	var ordered []string
	chosen := map[string]scoped{}
	for _, dir := range dirs {
		cfg, err := read(dir)
		if err != nil {
			return Resources{}, err
		}
		for _, raw := range cfg.entries {
			e, err := decode(dir, raw)
			if err != nil {
				_, _ = fmt.Fprintln(w, "Skipping package:", err)
				continue
			}
			old, exists := chosen[e.src.key]
			if e.Autoload != nil && !*e.Autoload {
				if !exists {
					continue
				}
				dirBase := old.dir
				if e.Extensions == nil {
					e.Extensions = old.Extensions
				}
				if e.Skills == nil {
					e.Skills = old.Skills
				}
				if e.Themes == nil {
					e.Themes = old.Themes
				}
				if e.Prompts == nil {
					e.Prompts = old.Prompts
				}
				e.src = old.src
				chosen[e.src.key] = scoped{e, dirBase}
				continue
			}
			if !exists {
				ordered = append(ordered, e.src.key)
			}
			chosen[e.src.key] = scoped{e, dir}
		}
	}
	var r Resources
	for _, key := range ordered {
		item := chosen[key]
		root, err := item.src.resolve(ctx, item.dir, false, offline)
		var found Resources
		if err == nil {
			found, err = discover(root, item.declaration)
		}
		if err != nil {
			_, _ = fmt.Fprintf(w, "Skipping package %s: %v\n", item.Source, err)
			continue
		}
		if len(found.Extensions) > 0 {
			scope := "user"
			if item.dir != dirs[0] {
				scope = "project"
			}
			found.ExtensionPackages = []ExtensionPackage{{Root: root, Source: item.Source, Scope: scope}}
		}
		r.merge(found)
	}
	return r, ctx.Err()
}

// Explicit resolves only sources passed by the caller.
func Explicit(ctx context.Context, dir string, explicit []string, offline bool) (Resources, error) {
	var r Resources
	for _, raw := range explicit {
		s, err := parse(".", raw)
		if err != nil {
			return r, err
		}
		root, err := s.resolve(ctx, filepath.Join(dir, "tmp", "extensions"), false, offline)
		if err != nil {
			return r, err
		}
		found, err := discover(root, declaration{})
		if err == nil && len(found.Extensions) == 0 {
			found.Extensions, err = entryPoints(root)
		}
		if err != nil {
			return r, err
		}
		if len(found.Extensions) > 0 {
			found.ExtensionPackages = []ExtensionPackage{{Root: root, Source: raw, Scope: "temporary"}}
		}
		r.merge(found)
	}
	return r, ctx.Err()
}
