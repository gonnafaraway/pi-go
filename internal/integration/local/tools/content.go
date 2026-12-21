package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
)

func (s Set) Parallel(name string) bool {
	switch name {
	case "read", "grep", "ls", "find":
		return true
	}
	return false
}

func (s Set) ExecuteContent(ctx context.Context, name string, data json.RawMessage) ([]agent.Block, error) {
	if name == "read" && slices.ContainsFunc(s.defs, func(t agent.Tool) bool { return t.Name == "read" }) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var a args
		if err := json.Unmarshal(data, &a); err != nil {
			return nil, err
		}
		if err := a.validate(name); err != nil {
			return nil, err
		}
		if strings.HasPrefix(a.Path, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return nil, err
			}
			a.Path = filepath.Join(home, a.Path[2:])
		}
		if blocks, err := s.imageFile(a.Path); err != nil || blocks != nil {
			return blocks, err
		}
	}
	text, err := s.Execute(ctx, name, data)
	return agent.Text(text), err
}

func (s Set) imageFile(path string) ([]agent.Block, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	prefix, err := io.ReadAll(io.LimitReader(f, 512))
	if err != nil {
		return nil, err
	}
	mime := http.DetectContentType(prefix)
	switch mime {
	case "image/jpeg", "image/png", "image/webp", "image/gif", "image/bmp":
	default:
		return nil, nil
	}
	const maxSize = 12 << 20
	rest, err := io.ReadAll(io.LimitReader(f, maxSize+1-int64(len(prefix))))
	if err != nil {
		return nil, err
	}
	if len(prefix)+len(rest) > maxSize {
		return nil, errors.New("image exceeds 12 MiB")
	}
	note := fmt.Sprintf("Read image file [%s]", mime)
	block, dimensions, err := s.images.Prepare(append(prefix, rest...), mime)
	if err != nil {
		return nil, err
	}
	if dimensions != "" {
		note += "\n" + dimensions
	}
	return []agent.Block{{Type: "text", Text: note}, block}, nil
}
