// Package preferences updates individual profile settings while preserving unknown fields.
package preferences

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

type document map[string]json.RawMessage

// Set applies a dotted path under the profile lock. Nil removes the leaf.
func Set(ctx context.Context, dir, key string, value any) error {
	if dir == "" || key == "" {
		return errors.New("profile directory and key required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "settings.json")
	lock := flock.New(path + ".pi-go.lock")
	defer func() { _ = lock.Close() }()
	wait, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ok, err := lock.TryLockContext(wait, 10*time.Millisecond)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("settings file busy")
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	root := document{}
	if err == nil {
		if err = json.Unmarshal(data, &root); err != nil {
			return fmt.Errorf("read settings: %w", err)
		}
		if root == nil {
			return errors.New("expected a settings object")
		}
	}
	if err = root.set(key, value); err != nil {
		return err
	}
	data, err = json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".settings-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	_, err = file.Write(append(data, '\n'))
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (d document) set(key string, value any) error {
	name, rest, nested := strings.Cut(key, ".")
	if name == "" {
		return errors.New("empty settings key")
	}
	if nested {
		child := document{}
		if data, exists := d[name]; exists {
			if err := json.Unmarshal(data, &child); err != nil || child == nil {
				return fmt.Errorf("expected %q to be an object", name)
			}
		}
		if err := child.set(rest, value); err != nil {
			return err
		}
		value = child
	}
	if value == nil {
		delete(d, name)
		return nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	d[name] = data
	return nil
}
