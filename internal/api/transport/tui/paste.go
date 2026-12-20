package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/service/attachment"
)

type pastedImage struct {
	block        agent.Block
	marker, note string
}

type pasteResult struct {
	id    uint64
	image pastedImage
	text  string
	files []string
	err   error
}

// Read only after the user invokes the paste action. No image is sent until
// the draft is submitted with its corresponding marker still in place.
func (s *screen) pasteClipboard() tea.Cmd {
	s.pasteID++
	id, ctx := s.pasteID, s.ctx
	return func() tea.Msg {
		result := pasteResult{id: id}
		if runtime.GOOS == "darwin" {
			result.files, result.err = clipboardFiles(ctx)
			if result.err != nil || len(result.files) > 0 {
				return result
			}
		}
		data, err := clipboardPNG(ctx)
		if err != nil {
			result.err = err
			return result
		}
		if len(data) == 0 {
			result.text, result.err = clipboard.ReadAll()
			return result
		}
		if http.DetectContentType(data) != "image/png" {
			result.err = errors.New("clipboard did not return a PNG")
			return result
		}
		result.image.block, result.image.note, result.err = attachment.Prepare(data, "image/png")
		return result
	}
}

const readWindowsImage = `Add-Type -AssemblyName System.Windows.Forms
$image = [System.Windows.Forms.Clipboard]::GetImage()
if ($null -ne $image) {
 try {
  $buffer = [System.IO.MemoryStream]::new()
  try {
   $image.Save($buffer, [System.Drawing.Imaging.ImageFormat]::Png)
   $buffer.WriteTo([Console]::OpenStandardOutput())
  } finally { $buffer.Dispose() }
 } finally { $image.Dispose() }
}`

func clipboardPNG(parent context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch {
	case runtime.GOOS == "windows":
		cmd = exec.CommandContext(
			ctx,
			"powershell.exe",
			"-NoProfile",
			"-WindowStyle", "Hidden",
			"-NonInteractive",
			"-STA",
			"-Command",
			readWindowsImage,
		)
	case runtime.GOOS == "darwin":
		cmd = exec.CommandContext(ctx, "pngpaste", "-")
	case os.Getenv("WAYLAND_DISPLAY") != "":
		cmd = exec.CommandContext(ctx, "wl-paste", "--type", "image/png")
	case os.Getenv("DISPLAY") != "":
		cmd = exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-t", "image/png", "-o")
	default:
		return nil, nil
	}
	cmd.WaitDelay = time.Second
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		_ = pipe.Close()
		if errors.Is(err, exec.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	const limit = 32 << 20
	var buffer bytes.Buffer
	_, readErr := io.Copy(&buffer, io.LimitReader(pipe, limit+1))
	if readErr != nil || buffer.Len() > limit {
		cancel()
	}
	err = cmd.Wait()
	if buffer.Len() > limit {
		return nil, errors.New("clipboard image exceeds 32 MiB")
	}
	if readErr != nil {
		return nil, readErr
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// Clipboard utilities normally exit nonzero when the clipboard is text.
	if err != nil {
		if buffer.Len() == 0 {
			return nil, nil
		}
		return nil, err
	}
	return buffer.Bytes(), nil
}

func (s *screen) acceptPaste(v pasteResult) tea.Cmd {
	if v.id != s.pasteID || s.picker != nil || s.searching || s.extensions.dialog != nil || s.pendingShare != nil ||
		s.pendingImport != "" {
		return nil
	}
	if v.err != nil {
		s.status = "Clipboard unavailable: " + safe(v.err.Error())
		return nil
	}
	if len(v.files) > 0 {
		v.text = pathsAtCursor(s.snapshot(), v.files)
	}
	if v.image.block.Type == "image" {
		if s.cancel != nil {
			s.status = "Wait for this turn to finish before attaching an image"
			return nil
		}
		v.image.marker = fmt.Sprintf("[Image #%d]", len(s.pasted)+1)
		s.pasted = append(s.pasted, v.image)
		v.text = v.image.marker
	}
	if v.text == "" {
		return nil
	}
	s.edits.push(s.snapshot())
	s.editor.InsertString(safe(v.text))
	return s.suggest()
}

func (s *screen) clearPaste() {
	s.pasteID++
	s.pasted = nil
}

func (s *screen) hasPastedImage(text string) bool {
	for _, item := range s.pasted {
		if strings.Contains(text, item.marker) {
			return true
		}
	}
	return false
}

func (s *screen) promptImages(text string) (string, []agent.Block) {
	images := s.options.Images
	for _, item := range s.pasted {
		if strings.Contains(text, item.marker) {
			images = append(images, item.block)
			text = strings.ReplaceAll(text, item.marker, item.note)
		}
	}
	s.clearPaste()
	text = strings.TrimSpace(text)
	if text == "" && len(images) > 0 {
		text = "Describe the attached image(s)."
	}
	return text, images
}
