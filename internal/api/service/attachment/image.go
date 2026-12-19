// Package attachment prepares image blocks before they enter the conversation.
package attachment

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"net/http"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

const maxEncoded = 4718592

func Prepare(data []byte, mime string) (agent.Block, string, error) {
	if http.DetectContentType(data) != mime {
		return agent.Block{}, "", errors.New("image MIME type mismatch")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return agent.Block{}, "", fmt.Errorf("read image dimensions: %w", err)
	}
	w, h := cfg.Width, cfg.Height
	if w <= 0 || h <= 0 || w > 64000000/h {
		return agent.Block{}, "", errors.New("image dimensions exceed decoding limit")
	}
	block := func(raw []byte, kind string) agent.Block {
		return agent.Block{Type: "image", MIMEType: kind, Data: base64.StdEncoding.EncodeToString(raw)}
	}
	if max(w, h) <= 2000 && base64.StdEncoding.EncodedLen(len(data)) <= maxEncoded {
		return block(data, mime), "", nil
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return agent.Block{}, "", fmt.Errorf("decode image: %w", err)
	}
	scale := min(1.0, 2000/float64(max(w, h)))
	for range 8 {
		x, y := max(1, int(math.Round(float64(w)*scale))), max(1, int(math.Round(float64(h)*scale)))
		dst := image.NewRGBA(image.Rect(0, 0, x, y))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		var buf bytes.Buffer
		kind := "image/png"
		if err = png.Encode(&buf, dst); err != nil {
			return agent.Block{}, "", err
		}
		if base64.StdEncoding.EncodedLen(buf.Len()) > maxEncoded {
			buf.Reset()
			kind = "image/jpeg"
			if err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 80}); err != nil {
				return agent.Block{}, "", err
			}
		}
		if base64.StdEncoding.EncodedLen(buf.Len()) <= maxEncoded {
			note := fmt.Sprintf("[Image: original %dx%d, displayed at %dx%d]", w, h, x, y)
			return block(buf.Bytes(), kind), note, nil
		}
		scale *= 0.75
	}
	return agent.Block{}, "", errors.New("cannot fit image within encoded byte limit")
}
