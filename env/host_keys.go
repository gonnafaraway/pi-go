package env

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"golang.org/x/crypto/ssh"
)

// ErrHostKeyChanged means an alias already has a different key of this type.
var ErrHostKeyChanged = errors.New("SSH host key changed")

// AcceptHostKey adds independently verified OpenSSH known_hosts lines. Each
// line must name only this alias. A conflict rejects the entire change.
func (t SSHTarget) AcceptHostKey(ctx context.Context, lines ...string) error {
	if len(lines) == 0 {
		return errors.New("expected a verified SSH host key")
	}
	return t.changeHostKeys(ctx, lines)
}

// ForgetHostKey removes the alias's plain pins from the dedicated trust file.
// Call only after confirming key rotation with the owner of the host.
func (t SSHTarget) ForgetHostKey(ctx context.Context) error {
	return t.changeHostKeys(ctx, nil)
}

func (t SSHTarget) changeHostKeys(ctx context.Context, added []string) error {
	if !sshField.MatchString(t.HostKeyAlias) {
		return errors.New("invalid SSH host key alias")
	}
	path := t.KnownHostsFile
	if _, err := sshPath(path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	lock := flock.New(path + ".pi-go.lock")
	ok, err := lock.TryLockContext(ctx, 10*time.Millisecond)
	if err != nil {
		return fmt.Errorf("lock known hosts: %w", err)
	}
	if !ok {
		return errors.New("known hosts file is busy")
	}
	defer func() { _ = lock.Unlock() }()
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var data []byte
	if info != nil {
		if !info.Mode().IsRegular() {
			return errors.New("known hosts must be a regular file")
		}
		data, err = os.ReadFile(path)
		if err != nil {
			return err
		}
	}
	next, err := mergeHostKeys(data, t.HostKeyAlias, added)
	if err != nil || bytes.Equal(data, next) {
		return err
	}
	return replaceHostKeys(path, next)
}

func replaceHostKeys(path string, next []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".known-hosts-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(next)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func mergeHostKeys(data []byte, alias string, added []string) ([]byte, error) {
	var out bytes.Buffer
	trusted := make(map[string]string)
	for line := range strings.SplitAfterSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && strings.EqualFold(fields[0], alias) {
			if len(added) == 0 {
				continue
			}
			if len(fields) < 3 {
				return nil, fmt.Errorf("invalid existing host key for %s", alias)
			}
			if known, ok := trusted[fields[1]]; ok && known != fields[2] {
				return nil, fmt.Errorf("%w for %s (%s)", ErrHostKeyChanged, alias, fields[1])
			}
			trusted[fields[1]] = fields[2]
		}
		out.WriteString(line)
	}
	for _, line := range added {
		line = strings.TrimSpace(line)
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[0] != alias || strings.ContainsAny(line, "\r\n\x00") {
			return nil, fmt.Errorf("expected a plain SSH host key for %s", alias)
		}
		_, _, key, _, rest, err := ssh.ParseKnownHosts([]byte(line))
		if err != nil || len(rest) != 0 || key.Type() != fields[1] {
			return nil, fmt.Errorf("invalid SSH host key for %s", alias)
		}
		if _, ok := key.(*ssh.Certificate); ok {
			return nil, errors.New("expected a plain SSH host key")
		}
		if known, ok := trusted[fields[1]]; ok {
			if known != fields[2] {
				return nil, fmt.Errorf("%w for %s (%s)", ErrHostKeyChanged, alias, fields[1])
			}
			continue
		}
		trusted[fields[1]] = fields[2]
		if out.Len() > 0 && out.Bytes()[out.Len()-1] != '\n' {
			out.WriteByte('\n')
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.Bytes(), nil
}
