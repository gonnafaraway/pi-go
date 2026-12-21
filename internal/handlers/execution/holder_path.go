package execution

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type holderPath struct {
	folder, id string
}

func hashPrefix(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:6])
}

func validTerminalID(id string) bool {
	if len(id) != 12 {
		return false
	}
	for _, c := range id {
		if (c < 'a' || c > 'z') && (c < '2' || c > '7') {
			return false
		}
	}
	return true
}

// Both directory components are checked before using any metadata or socket.
func scopeFolder(scope string, create bool) (string, error) {
	user, err := holderUser()
	if err != nil {
		return "", err
	}
	dir := os.TempDir()
	for _, name := range []string{"pi-env-" + user, hashPrefix(scope)} {
		dir = filepath.Join(dir, name)
		if create {
			if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				return "", err
			}
		}
		info, err := os.Lstat(dir)
		if err != nil {
			return "", err
		}
		if !info.IsDir() || !privateFolder(info) {
			return "", os.ErrPermission
		}
	}
	return dir, nil
}

func (p holderPath) metadata() string { return filepath.Join(p.folder, p.id+".json") }

func (p holderPath) remove() {
	_ = os.Remove(p.metadata())
	p.removeAddress()
}

func terminalIDs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, entry := range entries {
		id, found := strings.CutSuffix(entry.Name(), ".json")
		if found && validTerminalID(id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}
