package tui

import (
	"bytes"
	"io"
	"os"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	xwindows "github.com/charmbracelet/x/windows"
	"golang.org/x/sys/windows"
)

// Keep the terminal descriptor for Bubble Tea's raw mode and restoration,
// but expose a byte stream instead of the native console reader. Ultraviolet's
// Win32 reader reuses a byte slice while its decoder can still be reading it.
// Its stream reader owns each input buffer independently.
type consoleInput struct {
	term.File
	mu      sync.Mutex
	closed  bool
	pending bytes.Buffer
	high    rune
}

func terminalInput(in io.Reader) (io.Reader, func()) {
	f, ok := in.(*os.File)
	if !ok || f != os.Stdin || !term.IsTerminal(f.Fd()) {
		return in, func() {}
	}
	r := &consoleInput{File: f}
	return r, func() {
		r.mu.Lock()
		r.closed = true
		r.mu.Unlock()
	}
}

func (r *consoleInput) originalInput() io.Reader { return r.File }

func (r *consoleInput) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, io.EOF
	}
	if r.pending.Len() > 0 {
		return r.pending.Read(p)
	}
	h := windows.Handle(r.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return 0, err
	}
	if mode&windows.ENABLE_VIRTUAL_TERMINAL_INPUT != 0 && mode&windows.ENABLE_WINDOW_INPUT == 0 {
		if err := windows.SetConsoleMode(h, mode|windows.ENABLE_WINDOW_INPUT); err != nil {
			return 0, err
		}
	}
	// Bound a read so the framework can cancel before handing stdin to an
	// editor, a sign-in prompt or the next startup dialog.
	const wait = 100 * time.Millisecond
	status, err := windows.WaitForSingleObject(h, uint32(wait/time.Millisecond))
	if err != nil {
		return 0, err
	}
	if status == uint32(windows.WAIT_TIMEOUT) {
		return 0, nil
	}
	var count uint32
	if err := xwindows.GetNumberOfConsoleInputEvents(h, &count); err != nil {
		return 0, err
	}
	if count == 0 {
		time.Sleep(10 * time.Millisecond)
		return 0, nil
	}
	var records [128]xwindows.InputRecord
	var n uint32
	if err := xwindows.ReadConsoleInput(h, &records[0], min(count, uint32(len(records))), &n); err != nil {
		return 0, err
	}
	for i := range n {
		rec := &records[i]
		switch rec.EventType {
		case xwindows.KEY_EVENT:
			key := rec.KeyEvent()
			// ConPTY emits Alt+numpad with an empty character between
			// UTF-16 halves. The character arrives on the Alt release.
			if key.Char == 0 && key.ControlKeyState&(xwindows.LEFT_ALT_PRESSED|xwindows.RIGHT_ALT_PRESSED) != 0 {
				continue
			}
			const vkMenu = 0x12
			if key.KeyDown || utf16.IsSurrogate(key.Char) || key.VirtualKeyCode == vkMenu && key.Char != 0 {
				r.appendKey(key.Char, key.RepeatCount)
			}
		case xwindows.WINDOW_BUFFER_SIZE_EVENT:
			size := rec.WindowBufferSizeEvent().Size
			r.pending.WriteString(ansi.WindowOp(8, int(size.Y), int(size.X)))
		case xwindows.FOCUS_EVENT:
			if rec.FocusEvent().SetFocus {
				r.pending.WriteString(ansi.Focus)
			} else {
				r.pending.WriteString(ansi.Blur)
			}
		}
	}
	if r.pending.Len() == 0 {
		return 0, nil
	}
	return r.pending.Read(p)
}

func (r *consoleInput) appendKey(ch rune, repeat uint16) {
	if r.high != 0 {
		if ch >= 0xdc00 && ch <= 0xdfff {
			ch = utf16.DecodeRune(r.high, ch)
		} else {
			r.pending.WriteRune('\uFFFD')
		}
		r.high = 0
	}
	if ch >= 0xd800 && ch <= 0xdbff {
		r.high = ch
		return
	}
	for range max(1, repeat) {
		r.pending.WriteRune(ch)
	}
}
