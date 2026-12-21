package chord

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

func (d *Directory) LoadCopy(ctx context.Context, id string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := chord.CheckID(id); err != nil {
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
	var pointer chord.CopyPointer
	if json.Unmarshal(data, &pointer) != nil || !chord.ValidCopyID(pointer.Copy) {
		return ""
	}
	return pointer.Copy
}

func (d *Directory) SaveCopy(ctx context.Context, p chord.CopyPointer) error {
	if !chord.ValidCopyID(p.Copy) {
		return errors.New("invalid backup copy ID")
	}
	finish, err := d.begin(ctx, p.CopyOf)
	if err != nil {
		return err
	}
	defer finish()
	return d.writeJSON(ctx, p.CopyOf+".copy", p)
}
