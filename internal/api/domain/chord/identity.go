package chord

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var sessionID = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*$`)

// CopyPointer is the local .copy record used by Pi Roam. It redirects future
// uploads from this device to a separate remote session after a conflict.
type CopyPointer struct {
	Copy   string `json:"copy"`
	CopyOf string `json:"copyOf"`
	At     string `json:"at"`
}

var copyID = regexp.MustCompile(`^[0-9a-f]{8}$`)

func CheckID(id string) error {
	if !sessionID.MatchString(id) || !filepath.IsLocal(id) || strings.HasSuffix(id, ".") {
		return fmt.Errorf("invalid sync session ID %q", id)
	}
	return nil
}

func ValidCopyID(id string) bool { return copyID.MatchString(id) }
