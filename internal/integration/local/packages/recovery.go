package packages

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/gofrs/flock"
)

const (
	releaseJournal = ".pi-release.pending"
	journalCopy    = releaseJournal + ".copy"
)

type replacement struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

// The OS releases the lock even if the updater is killed. Keep the empty
// file in place: unlinking the lock could give a new writer a different inode.
func lockRelease(dir string) (*flock.Flock, error) {
	path := filepath.Join(dir, ".pi-installing")
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Size() != 0 {
			return nil, fmt.Errorf("unrecognized update lock %s", path)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	lock := flock.New(path)
	ok, err := lock.TryLock()
	if err != nil || !ok {
		_ = lock.Close()
		if err == nil {
			err = errors.New("another release update is running")
		}
		return nil, err
	}
	return lock, nil
}

func binaryDigest(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("expected a regular executable at %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	digest := sha256.New()
	_, err = io.Copy(digest, f)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// Record both sides before the first rename. Recovery only operates on the
// fixed command names for this platform and never executes journal contents.
func recordBundle(dir, stage string, commands []string) error {
	entries := make(map[string]replacement, len(commands))
	for _, name := range commands {
		before, err := binaryDigest(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		after, err := binaryDigest(filepath.Join(stage, name))
		if err != nil {
			return err
		}
		entries[name] = replacement{Before: before, After: after}
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	// Never switch an executable until both independent records are durable.
	for _, name := range []string{releaseJournal, journalCopy} {
		if err := writeJournal(dir, name, data); err != nil {
			return err
		}
	}
	return syncInstallDir(dir)
}

func writeJournal(dir, name string, data []byte) error {
	tmp, err := os.CreateTemp(dir, ".pi-release-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}

func syncInstallDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

func finishBundle(dir string) error {
	if err := syncInstallDir(dir); err != nil {
		return err
	}
	for _, name := range []string{journalCopy, releaseJournal} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return syncInstallDir(dir)
}

func hasPendingBundle(dir string) (bool, error) {
	for _, name := range []string{releaseJournal, journalCopy} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			return true, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

// Older releases wrote only the primary file. Either copy can survive alone.
// A truncated prefix is unambiguous. Never guess between conflicting records.
func readJournal(dir string) ([]byte, error) {
	var data []byte
	for _, name := range []string{releaseJournal, journalCopy} {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > 4096 {
			return nil, errors.New("unrecognized release journal")
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if bytes.HasPrefix(raw, data) {
			data = raw
		} else if !bytes.HasPrefix(data, raw) {
			return nil, errors.New("conflicting release journals")
		}
	}
	return data, nil
}

// recoverBundle is called under the release lock. A fully installed set is
// committed, a partial set is rolled back. Validate every path before moving
// any file, so a manual repair or a changed backup cannot be overwritten.
func (r release) recoverBundle(dir string) error {
	raw, err := readJournal(dir)
	if err != nil || raw == nil {
		return err
	}
	var entries map[string]replacement
	if err = json.Unmarshal(raw, &entries); err != nil {
		return fmt.Errorf("read release journal: %w", err)
	}
	commands := r.journalNames()
	if _, ok := entries[r.binary()]; !ok {
		return errors.New("release journal does not include the CLI")
	}
	for name, pair := range entries {
		if !slices.Contains(commands, name) || !validDigest(pair.Before) || !validDigest(pair.After) {
			return errors.New("invalid release journal entry")
		}
	}
	var changed []string
	complete := true
	for _, name := range commands {
		pair, ok := entries[name]
		if !ok {
			continue
		}
		exe := filepath.Join(dir, name)
		sum, err := binaryDigest(exe)
		missing := errors.Is(err, os.ErrNotExist)
		if err != nil && !missing {
			return err
		}
		if !missing {
			if sum != pair.Before && sum != pair.After {
				return fmt.Errorf("executable changed during recovery: %s", exe)
			}
			if err := r.checkBinary(exe, name); err != nil {
				return fmt.Errorf("validate %s: %w", exe, err)
			}
		}
		complete = complete && sum == pair.After
		if sum != pair.Before {
			changed = append(changed, name)
		}
	}
	if !complete {
		if err := r.rollbackInterrupted(dir, entries, changed); err != nil {
			return err
		}
	}
	return finishBundle(dir)
}

func validDigest(s string) bool {
	data, err := hex.DecodeString(s)
	return err == nil && len(data) == sha256.Size
}

func (r release) rollbackInterrupted(dir string, entries map[string]replacement, changed []string) error {
	for _, name := range changed {
		backup := filepath.Join(dir, name) + ".previous"
		sum, err := binaryDigest(backup)
		if err != nil {
			return err
		}
		if sum != entries[name].Before {
			return fmt.Errorf("backup changed during recovery: %s", backup)
		}
		if err := r.checkBinary(backup, name); err != nil {
			return fmt.Errorf("validate %s: %w", backup, err)
		}
	}
	for _, name := range slices.Backward(changed) {
		if err := restorePrevious(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}
