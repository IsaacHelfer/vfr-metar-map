//go:build windows

package main

// The app's own window: a native Win32 window hosting Microsoft WebView2
// (the Edge engine built into Windows 10/11), so there's no browser window,
// tabs or browser shortcuts. Full screen is done by switching the window to
// a borderless popup that covers its monitor.

import (
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
)

var (
	user32            = syscall.NewLazyDLL("user32.dll")
	pGetWindowLongPtr = user32.NewProc("GetWindowLongPtrW")
	pSetWindowLongPtr = user32.NewProc("SetWindowLongPtrW")
	pSetWindowPos     = user32.NewProc("SetWindowPos")
	pGetWindowRect    = user32.NewProc("GetWindowRect")
	pMonitorFromWin   = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfo   = user32.NewProc("GetMonitorInfoW")
	pShowWindow       = user32.NewProc("ShowWindow")
	pLoadImage        = user32.NewProc("LoadImageW")
	pSendMessage      = user32.NewProc("SendMessageW")
	pMessageBox       = user32.NewProc("MessageBoxW")
	pSetDpiAwareness  = user32.NewProc("SetProcessDpiAwarenessContext")
)

const (
	gwlStyle           = ^uintptr(15) // -16
	wsOverlappedWindow = 0x00CF0000
	wsPopup            = 0x80000000
	wsVisible          = 0x10000000
	swpFrameChanged    = 0x0020
	swpNoOwnerZOrder   = 0x0200
	swpNoZOrder        = 0x0004
	monitorDefaultNear = 2
	swShowMaximized    = 3
	swShowNormal       = 1
	imageIcon          = 1
	lrLoadFromFile     = 0x10
	lrDefaultSize      = 0x40
	wmSetIcon          = 0x0080
	mbIconInformation  = 0x40
)

type rect struct{ Left, Top, Right, Bottom int32 }

type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

type winState struct {
	mu        sync.Mutex
	w         webview2.WebView
	hwnd      uintptr
	full      bool
	savedRect rect
	haveSaved bool
}

var win winState

func (s *winState) setFullscreen(full bool) {
	h := s.hwnd
	if h == 0 || full == s.full {
		return
	}
	if full {
		var r rect
		pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
		s.savedRect, s.haveSaved = r, true
		mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
		mon, _, _ := pMonitorFromWin.Call(h, monitorDefaultNear)
		pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
		pSetWindowLongPtr.Call(h, gwlStyle, wsPopup|wsVisible)
		m := mi.Monitor
		pSetWindowPos.Call(h, 0, uintptr(m.Left), uintptr(m.Top), uintptr(m.Right-m.Left), uintptr(m.Bottom-m.Top), swpFrameChanged|swpNoOwnerZOrder)
	} else {
		pSetWindowLongPtr.Call(h, gwlStyle, wsOverlappedWindow|wsVisible)
		r := s.savedRect
		if !s.haveSaved || r.Right-r.Left < 400 {
			mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
			mon, _, _ := pMonitorFromWin.Call(h, monitorDefaultNear)
			pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
			w, hh := int32(1280), int32(800)
			cx := (mi.Work.Left + mi.Work.Right - w) / 2
			cy := (mi.Work.Top + mi.Work.Bottom - hh) / 2
			r = rect{cx, cy, cx + w, cy + hh}
		}
		pSetWindowPos.Call(h, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), swpFrameChanged|swpNoOwnerZOrder|swpNoZOrder)
		pShowWindow.Call(h, swShowNormal)
	}
	s.full = full
}

func setWindowIcon(h uintptr) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	ico, _ := syscall.UTF16PtrFromString(filepath.Join(filepath.Dir(exe), "icon.ico"))
	hIcon, _, _ := pLoadImage.Call(0, uintptr(unsafe.Pointer(ico)), imageIcon, 0, 0, lrLoadFromFile|lrDefaultSize)
	if hIcon != 0 {
		pSendMessage.Call(h, wmSetIcon, 0, hIcon)
		pSendMessage.Call(h, wmSetIcon, 1, hIcon)
	}
}

// runWindow opens the app window and blocks until it is closed. It returns
// false if WebView2 isn't available, so the caller can fall back.
func runWindow(url string, kiosk bool) bool {
	// Per-monitor DPI awareness (v2) so the map is sharp on scaled displays.
	if pSetDpiAwareness.Find() == nil {
		pSetDpiAwareness.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	}
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  filepath.Join(dataDir(), "webview"),
		WindowOptions: webview2.WindowOptions{
			Title: "VFR METAR Map", Width: 1280, Height: 800, Center: true,
		},
	})
	if w == nil {
		return false
	}
	defer w.Destroy()
	win.w = w
	win.hwnd = uintptr(w.Window())
	setWindowIcon(win.hwnd)

	w.Bind("appToggleFullscreen", func() bool {
		w.Dispatch(func() { win.setFullscreen(!win.full) })
		return true
	})
	w.Bind("appQuit", func() bool {
		w.Dispatch(func() { w.Terminate() })
		return true
	})
	w.Bind("appSetDisplay", func(mode string) bool {
		w.Dispatch(func() { win.setFullscreen(mode != "windowed") })
		return true
	})

	setMu.Lock()
	full := kiosk || settings.Display != "windowed"
	setMu.Unlock()
	if full {
		win.setFullscreen(true)
	}
	w.Navigate(url)
	w.Run()
	return true
}

func webviewMissing() {
	t, _ := syscall.UTF16PtrFromString("VFR METAR Map")
	m, _ := syscall.UTF16PtrFromString("This app needs the Microsoft Edge WebView2 Runtime, which wasn't found. It will open in Microsoft Edge instead.\n\nYou can install WebView2 from microsoft.com/edge/webview2.")
	pMessageBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), mbIconInformation)
}
