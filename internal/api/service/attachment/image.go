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

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

const maxEncoded = 4718592

func Prepare(data []byte, mime string) (agent.Block, string, error) {
	return Fit(data, mime, catalog.Resize{})
}

func dimensions(data []byte, mime string) (image.Config, error) {
	if http.DetectContentType(data) != mime {
		return image.Config{}, errors.New("image MIME type mismatch")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return image.Config{}, fmt.Errorf("read image dimensions: %w", err)
	}
	w, h := cfg.Width, cfg.Height
	if w <= 0 || h <= 0 || w > 64000000/h {
		return image.Config{}, errors.New("image dimensions exceed decoding limit")
	}
	return cfg, nil
}

func imageBlock(raw []byte, kind string) agent.Block {
	return agent.Block{Type: "image", MIMEType: kind, Data: base64.StdEncoding.EncodeToString(raw)}
}

func Fit(data []byte, mime string, limits catalog.Resize) (agent.Block, string, error) {
	if limits.MaxWidth <= 0 {
		limits.MaxWidth = 2000
	}
	if limits.MaxHeight <= 0 {
		limits.MaxHeight = 2000
	}
	if limits.MaxBytes <= 0 {
		limits.MaxBytes = maxEncoded
	}
	if limits.JPEGQuality <= 0 || limits.JPEGQuality > 100 {
		limits.JPEGQuality = 80
	}
	cfg, err := dimensions(data, mime)
	if err != nil {
		return agent.Block{}, "", err
	}
	w, h := cfg.Width, cfg.Height
	// BMP is accepted by read, but common image APIs require PNG or JPEG.
	if mime != "image/bmp" && w <= limits.MaxWidth && h <= limits.MaxHeight &&
		base64.StdEncoding.EncodedLen(len(data)) <= limits.MaxBytes {
		return imageBlock(data, mime), "", nil
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return agent.Block{}, "", fmt.Errorf("decode image: %w", err)
	}
	scale := min(1.0, float64(limits.MaxWidth)/float64(w), float64(limits.MaxHeight)/float64(h))
	for range 8 {
		x, y := max(1, int(math.Round(float64(w)*scale))), max(1, int(math.Round(float64(h)*scale)))
		dst := image.NewRGBA(image.Rect(0, 0, x, y))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		var buf bytes.Buffer
		kind := "image/png"
		if err = png.Encode(&buf, dst); err != nil {
			return agent.Block{}, "", err
		}
		if base64.StdEncoding.EncodedLen(buf.Len()) > limits.MaxBytes {
			buf.Reset()
			kind = "image/jpeg"
			if err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: limits.JPEGQuality}); err != nil {
				return agent.Block{}, "", err
			}
		}
		if base64.StdEncoding.EncodedLen(buf.Len()) <= limits.MaxBytes {
			note := fmt.Sprintf("[Image: original %dx%d, displayed at %dx%d]", w, h, x, y)
			return imageBlock(buf.Bytes(), kind), note, nil
		}
		scale *= 0.75
	}
	return agent.Block{}, "", errors.New("cannot fit image within encoded byte limit")
}
