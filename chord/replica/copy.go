package replica

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"regexp"
	"time"
)

// CopyPointer is the local .copy record used by Pi Roam. It redirects future
// uploads from this device to a separate remote session after a conflict.
type CopyPointer struct {
	Copy   string `json:"copy"`
	CopyOf string `json:"copyOf"`
	At     string `json:"at"`
}

var copyID = regexp.MustCompile(`^[0-9a-f]{8}$`)

func (d *Directory) LoadCopy(ctx context.Context, id string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := checkID(id); err != nil {
		return "", err
	}
	data, err := d.root.ReadFile(id + ".copy")
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return parseCopy(data), nil
}

func parseCopy(data []byte) string {
	var pointer CopyPointer
	if json.Unmarshal(data, &pointer) != nil || !copyID.MatchString(pointer.Copy) {
		return ""
	}
	return pointer.Copy
}

func (d *Directory) SaveCopy(ctx context.Context, p CopyPointer) error {
	if !copyID.MatchString(p.Copy) {
		return errors.New("invalid backup copy ID")
	}
	finish, err := d.begin(ctx, p.CopyOf)
	if err != nil {
		return err
	}
	defer finish()
	return d.writeJSON(ctx, p.CopyOf+".copy", p)
}

func (b *Backup) createCopy(ctx context.Context) (string, error) {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	id := b.opts.ID
	pointer := CopyPointer{
		Copy: hex.EncodeToString(buf[:]), CopyOf: id,
		At: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	}
	name := id + "." + pointer.Copy
	meta := map[string]any{"copyOf": id, "reason": "diverged", "from": b.opts.Device, "at": pointer.At}
	// Publish the description first. A crash may leave an empty description,
	// but a saved pointer always names a copy with its origin recorded.
	if err := b.opts.Remote.PutMeta(ctx, name, meta); err != nil {
		return "", err
	}
	if err := b.opts.Local.SaveCopy(ctx, pointer); err != nil {
		return "", err
	}
	return name, nil
}
