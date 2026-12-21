package tools

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"sync"
)

// Cache rendered text by content, not modification time. Reopening also
// respects permission changes, atomic replacement and symlink updates.
type readCache struct {
	buffers sync.Pool
	mu      sync.Mutex
	slots   [16]rendered
	next    int
}
type rendered struct {
	sum           [sha256.Size]byte
	offset, limit int
	text          string
}

func (c *readCache) read(a args) (string, error) {
	if c == nil {
		return read(a)
	}
	f, err := os.Open(a.Path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBytes {
		return ReadText(f, a.Offset, a.Limit)
	}
	buf, _ := c.buffers.Get().(*[maxBytes + 1]byte)
	if buf == nil {
		buf = new([maxBytes + 1]byte)
	}
	defer c.buffers.Put(buf)
	n, err := io.ReadFull(f, buf[:])
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", err
	}
	data := buf[:n]
	if len(data) > maxBytes {
		return ReadText(io.MultiReader(bytes.NewReader(data), f), a.Offset, a.Limit)
	}
	sum := sha256.Sum256(data)
	c.mu.Lock()
	for _, r := range c.slots {
		if r.offset == a.Offset && r.limit == a.Limit && r.sum == sum {
			c.mu.Unlock()
			return r.text, nil
		}
	}
	c.mu.Unlock()
	text, err := ReadText(bytes.NewReader(data), a.Offset, a.Limit)
	if err == nil {
		c.mu.Lock()
		c.slots[c.next] = rendered{sum: sum, offset: a.Offset, limit: a.Limit, text: text}
		c.next = (c.next + 1) % len(c.slots)
		c.mu.Unlock()
	}
	return text, err
}
