// Package roam implements the local command channel for Pi Roam hosts and clients.
package roam

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// Protocol selects a single channel and profile. A failed identity check
// never triggers a retry against a different protocol.
type Protocol uint8

const (
	PiRoam Protocol = iota
	LegacyP4
)

func (p Protocol) String() string {
	if p == LegacyP4 {
		return "p4"
	}
	return "pi-roam"
}

type Client struct {
	Dir      string
	Protocol Protocol
}

var (
	piName   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	variable = regexp.MustCompile(`%[^%]+%`)
)

func dataRoot(home string) string {
	switch runtime.GOOS {
	case "windows":
		local := os.Getenv("LOCALAPPDATA")
		if !filepath.IsAbs(local) {
			local = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(local, "Pi")
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Pi")
	default:
		root := os.Getenv("XDG_DATA_HOME")
		if !filepath.IsAbs(root) {
			root = filepath.Join(home, ".local", "share")
		}
		return filepath.Join(root, "pi")
	}
}

// Choose uses the last occurrence of --pi or --dir, including the equals
// form. A named profile and an explicit directory are mutually exclusive.
func Choose(args []string) (Client, error) {
	return choose(args, false)
}

// WindowProfile rejects unrelated flags passed to the desktop entry point.
func WindowProfile(args []string) (Client, error) {
	return choose(args, true)
}

func choose(args []string, strict bool) (Client, error) {
	var name, dir string
	var protocol Protocol
	for i := 0; i < len(args); i++ {
		if args[i] == "--legacy-p4" {
			protocol = LegacyP4
			continue
		}
		key, value, found := strings.Cut(args[i], "=")
		if key != "--pi" && key != "--dir" {
			if strict && args[i] != "--updated" {
				return Client{}, fmt.Errorf("unknown desktop option %q", key)
			}
			continue
		}
		if !found {
			i++
			if i == len(args) || strings.HasPrefix(args[i], "--") {
				return Client{}, fmt.Errorf("%s requires a value", key)
			}
			value = args[i]
		}
		if value == "" {
			return Client{}, fmt.Errorf("%s requires a value", key)
		}
		if key == "--pi" {
			name = value
		} else {
			dir = value
		}
	}
	if name != "" && dir != "" {
		return Client{}, errors.New("--pi and --dir cannot be combined")
	}
	if dir != "" {
		if runtime.GOOS == "windows" {
			dir = variable.ReplaceAllStringFunc(dir, func(v string) string {
				if value, ok := os.LookupEnv(v[1 : len(v)-1]); ok {
					return value
				}
				return v
			})
		}
		absolute, err := filepath.Abs(dir)
		return Client{Dir: absolute, Protocol: protocol}, err
	}
	if name == "" {
		name = "default"
	}
	if !piName.MatchString(name) {
		return Client{}, errors.New("invalid local Pi name")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Client{}, err
	}
	return Client{Dir: filepath.Join(dataRoot(home), "pis", name), Protocol: protocol}, nil
}
