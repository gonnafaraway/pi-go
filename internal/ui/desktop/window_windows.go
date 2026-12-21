package desktop

import (
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

const (
	wmDestroy        = 0x0002
	wmMove           = 0x0003
	wmSize           = 0x0005
	wmFocus          = 0x0007
	wmClose          = 0x0010
	wmAction         = 0x8001
	wmRefused        = 0x8002
	overlappedWindow = 0x00cf0000
	useDefault       = 0x80000000
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	registerClass    = user32.NewProc("RegisterClassExW")
	createWindow     = user32.NewProc("CreateWindowExW")
	destroyWindow    = user32.NewProc("DestroyWindow")
	showWindow       = user32.NewProc("ShowWindow")
	getMessage       = user32.NewProc("GetMessageW")
	postMessage      = user32.NewProc("PostMessageW")
	translateMessage = user32.NewProc("TranslateMessage")
	dispatchMessage  = user32.NewProc("DispatchMessageW")
	defaultProc      = user32.NewProc("DefWindowProcW")
	postQuit         = user32.NewProc("PostQuitMessage")
	messageBox       = user32.NewProc("MessageBoxW")
	dpiAwareness     = user32.NewProc("SetProcessDpiAwarenessContext")
)

// Win32 WNDCLASSEXW and MSG. All browser calls run on the window thread.
type windowClass struct {
	size, style              uint32
	proc                     uintptr
	classExtra, windowExtra  int32
	instance                 windows.Handle
	icon, cursor, background uintptr
	menu, name               *uint16
	smallIcon                uintptr
}

type message struct {
	hwnd           uintptr
	id             uint32
	wParam, lParam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

type window struct {
	documents documentPolicy
	loginPath string
	handle    uintptr
	browser   *edge.Chromium
	actions   chan func()
}

func alert(text string) {
	body, _ := windows.UTF16PtrFromString(text)
	title, _ := windows.UTF16PtrFromString("Pi Roam")
	_, _, _ = messageBox.Call(0, uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(title)), 0x10)
}

func (w *window) create() error {
	// Use per-monitor DPI awareness on Windows 10 and newer.
	if dpiAwareness.Find() == nil {
		_, _, _ = dpiAwareness.Call(^uintptr(3))
	}
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(2, nil, &instance); err != nil {
		return err
	}
	name, _ := windows.UTF16PtrFromString("PiGoRoamWindow")
	title, _ := windows.UTF16PtrFromString("Pi Roam")
	class := windowClass{name: name, instance: instance, proc: windows.NewCallback(w.handleMessage)}
	class.size = uint32(unsafe.Sizeof(class))
	if result, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class))); result == 0 {
		return err
	}
	hwnd, _, err := createWindow.Call(
		0,
		uintptr(unsafe.Pointer(name)),
		uintptr(unsafe.Pointer(title)),
		overlappedWindow,
		useDefault,
		useDefault,
		1120,
		780,
		0,
		0,
		uintptr(instance),
		0,
	)
	if hwnd == 0 {
		return err
	}
	w.handle = hwnd
	return nil
}

func (w *window) show()           { _, _, _ = showWindow.Call(w.handle, 5) }
func (w *window) post(id uintptr) { _, _, _ = postMessage.Call(w.handle, id, 0, 0) }
func (w *window) destroy()        { _, _, _ = destroyWindow.Call(w.handle) }

func (w *window) handleMessage(hwnd, id, wp, lp uintptr) uintptr {
	switch id {
	case wmDestroy:
		_, _, _ = postQuit.Call(0)
		return 0
	case wmSize:
		if w.browser != nil {
			w.browser.Resize()
		}
	case wmMove:
		if w.browser != nil {
			_ = w.browser.NotifyParentWindowPositionChanged()
		}
	case wmFocus:
		if w.browser != nil {
			w.browser.Focus()
		}
	case wmAction:
		select {
		case action := <-w.actions:
			action()
		default:
		}
		return 0
	case wmRefused:
		alert("Pi Roam could not verify the local server or complete sign-in.")
		w.post(wmClose)
		return 0
	}
	result, _, _ := defaultProc.Call(hwnd, id, wp, lp)
	return result
}

func (w *window) loop() error {
	var m message
	for {
		ok, _, err := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		switch int32(ok) {
		case -1:
			return err
		case 0:
			return nil
		}
		_, _, _ = translateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}
