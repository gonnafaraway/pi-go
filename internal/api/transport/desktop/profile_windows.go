package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/sys/windows"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/roam"
)

func profileName(key string, protocol roam.Protocol) (string, error) {
	if !utf8.ValidString(key) {
		return "", errors.New("invalid Pi profile key")
	}
	digest := sha256.Sum256([]byte(protocol.String() + ":" + key))
	return hex.EncodeToString(digest[:]), nil
}

func plainPath(path string) string {
	if rest, found := strings.CutPrefix(path, `\\?\UNC\`); found {
		return `\\` + rest
	}
	return strings.TrimPrefix(path, `\\?\`)
}

// Resolve once so the command channel and the WebView2 profile always identify
// the same Pi, including when a junction or short Windows name was supplied.
func realDirectory(dir string) (string, error) {
	full, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	full = plainPath(full)
	extended := `\\?\` + full
	if server, found := strings.CutPrefix(full, `\\`); found {
		extended = `\\?\UNC\` + server
	}
	path, err := windows.UTF16PtrFromString(extended)
	if err != nil {
		return "", err
	}
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	h, err := windows.CreateFile(path, 0, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return full, nil
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	buf := make([]uint16, 32768)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil {
		return "", err
	}
	if n == 0 || int(n) >= len(buf) {
		return "", errors.New("cannot resolve Pi directory")
	}
	return filepath.Clean(plainPath(windows.UTF16ToString(buf[:n]))), nil
}
