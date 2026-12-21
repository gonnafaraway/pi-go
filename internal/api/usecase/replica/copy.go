package replica

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

func (b *Backup) createCopy(ctx context.Context) (string, error) {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	id := b.opts.ID
	pointer := chord.CopyPointer{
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
