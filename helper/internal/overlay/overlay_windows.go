//go:build windows

package overlay

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")
	kernel = syscall.NewLazyDLL("kernel32.dll")

	pRegisterClassEx  = user32.NewProc("RegisterClassExW")
	pCreateWindowEx   = user32.NewProc("CreateWindowExW")
	pDefWindowProc    = user32.NewProc("DefWindowProcW")
	pGetMessage       = user32.NewProc("GetMessageW")
	pTranslateMessage = user32.NewProc("TranslateMessage")
	pDispatchMessage  = user32.NewProc("DispatchMessageW")
	pPostQuitMessage  = user32.NewProc("PostQuitMessage")
	pPostMessage      = user32.NewProc("PostMessageW")
	pSetTimer         = user32.NewProc("SetTimer")
	pSetLayered       = user32.NewProc("SetLayeredWindowAttributes")
	pSetWindowPos     = user32.NewProc("SetWindowPos")
	pShowWindow       = user32.NewProc("ShowWindow")
	pInvalidateRect   = user32.NewProc("InvalidateRect")
	pBeginPaint       = user32.NewProc("BeginPaint")
	pEndPaint         = user32.NewProc("EndPaint")
	pGetDC            = user32.NewProc("GetDC")
	pReleaseDC        = user32.NewProc("ReleaseDC")
	pDrawText         = user32.NewProc("DrawTextW")
	pFillRect         = user32.NewProc("FillRect")
	pGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	pDestroyWindow    = user32.NewProc("DestroyWindow")
	pGetForeground    = user32.NewProc("GetForegroundWindow")
	pEnumWindows      = user32.NewProc("EnumWindows")
	pGetWindowText    = user32.NewProc("GetWindowTextW")
	pIsWindowVisible  = user32.NewProc("IsWindowVisible")

	pCreateFont       = gdi32.NewProc("CreateFontW")
	pCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	pSelectObject     = gdi32.NewProc("SelectObject")
	pSetTextColor     = gdi32.NewProc("SetTextColor")
	pSetBkMode        = gdi32.NewProc("SetBkMode")

	pGetModuleHandle = kernel.NewProc("GetModuleHandleW")
)

const (
	wsPopup         = 0x80000000
	wsExLayered     = 0x00080000
	wsExTransparent = 0x00000020 // mouse clicks fall through to the game
	wsExTopmost     = 0x00000008
	wsExToolWindow  = 0x00000080 // keeps it off the taskbar
	wsExNoActivate  = 0x08000000 // never takes keyboard focus

	wmDestroy = 0x0002
	wmPaint   = 0x000F
	wmClose   = 0x0010
	wmTimer   = 0x0113

	lwaAlpha       = 0x2
	swShowNoActive = 4
	swpNoActivate  = 0x0010
	smCxScreen     = 0
	dtCalcRect     = 0x400
	dtNoPrefix     = 0x800
	transparentBk  = 1

	padX, padY, lineGap = 14, 9, 3
)

type rect struct{ left, top, right, bottom int32 }

type paintStruct struct {
	hdc         uintptr
	erase       int32
	paint       rect
	restore     int32
	incUpdate   int32
	rgbReserved [32]byte
}

type wndClassEx struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSm     uintptr
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

// GameRunning reports whether the game's main window exists.
func GameRunning(string) bool {
	found := false
	cb := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		buf := make([]uint16, 256)
		n, _, _ := pGetWindowText.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if isGameTitle(syscall.UTF16ToString(buf[:n])) {
			found = true
			return 0
		}
		return 1
	})
	pEnumWindows.Call(cb, 0)
	return found
}

// GameFocused reports whether the game is the window in front.
func GameFocused() bool {
	hwnd, _, _ := pGetForeground.Call()
	if hwnd == 0 {
		return false
	}
	buf := make([]uint16, 256)
	n, _, _ := pGetWindowText.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return isGameTitle(syscall.UTF16ToString(buf[:n]))
}

func rgb(r, g, b byte) uintptr { return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16 }

// label is the one overlay window. Its fields are only touched on the window's
// own thread.
type label struct {
	src      Source
	hwnd     uintptr
	big      uintptr // headline font
	small    uintptr // detail font
	bg       uintptr
	lines    []string
	hot      bool
	shown    string
	shownHot bool
}

var current *label // the window procedure has no other way to find it

func font(height int32, weight int32) uintptr {
	face, _ := syscall.UTF16PtrFromString("Segoe UI")
	h, _, _ := pCreateFont.Call(uintptr(height), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
	return h
}

// measure returns the size of one line in the given font.
func measure(hdc, f uintptr, text string) (int32, int32) {
	pSelectObject.Call(hdc, f)
	u, _ := syscall.UTF16FromString(text)
	var r rect
	pDrawText.Call(hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&r)), dtCalcRect|dtNoPrefix)
	return r.right - r.left, r.bottom - r.top
}

// refresh re-reads the text and, if it changed, resizes the window to fit and
// keeps it at the top centre of the screen, above everything.
func (l *label) refresh() {
	// Only over the game: hide while another window is in front or the game is minimised.
	if l.src.OnlyOverGame && !GameFocused() {
		pShowWindow.Call(l.hwnd, 0)
		return
	}
	if vis, _, _ := pIsWindowVisible.Call(l.hwnd); vis == 0 {
		pShowWindow.Call(l.hwnd, swShowNoActive)
	}
	text := strings.TrimRight(l.src.Text(), "\n")
	hot := l.src.Highlight != nil && l.src.Highlight()
	if text == l.shown && hot == l.shownHot {
		// Re-assert "topmost": a game going full screen can push the label down.
		pSetWindowPos.Call(l.hwnd, ^uintptr(0), 0, 0, 0, 0, swpNoActivate|0x0001|0x0002)
		return
	}
	l.shown, l.shownHot, l.hot = text, hot, hot
	l.lines = strings.Split(text, "\n")

	hdc, _, _ := pGetDC.Call(l.hwnd)
	var width, height int32
	for i, line := range l.lines {
		f := l.small
		if i == 0 {
			f = l.big
		}
		w, h := measure(hdc, f, strings.TrimSpace(line)+"  ")
		if w > width {
			width = w
		}
		height += h + lineGap
	}
	pReleaseDC.Call(l.hwnd, hdc)
	width += 2 * padX
	height += 2*padY - lineGap

	screen, _, _ := pGetSystemMetrics.Call(smCxScreen)
	x := (int32(screen) - width) / 2
	pSetWindowPos.Call(l.hwnd, ^uintptr(0), uintptr(x), 12, uintptr(width), uintptr(height), swpNoActivate)
	pInvalidateRect.Call(l.hwnd, 0, 1)
}

func (l *label) paint() {
	var ps paintStruct
	hdc, _, _ := pBeginPaint.Call(l.hwnd, uintptr(unsafe.Pointer(&ps)))
	defer pEndPaint.Call(l.hwnd, uintptr(unsafe.Pointer(&ps)))

	full := rect{0, 0, 4000, 4000}
	pFillRect.Call(hdc, uintptr(unsafe.Pointer(&full)), l.bg)
	pSetBkMode.Call(hdc, transparentBk)

	y := int32(padY)
	for i, line := range l.lines {
		f, colour := l.small, rgb(0xa8, 0x9a, 0x86)
		if i == 0 {
			f, colour = l.big, rgb(0xec, 0xe3, 0xd2)
			if l.hot {
				colour = rgb(0xf0, 0xc0, 0x90)
			}
		} else if strings.HasPrefix(line, ">") {
			colour = rgb(0xec, 0xe3, 0xd2) // the player whose turn it is
		} else if strings.HasPrefix(line, "NOT CONNECTED") {
			colour = rgb(0xe2, 0x86, 0x7d)
		}
		text := strings.TrimSpace(line)
		_, h := measure(hdc, f, text)
		pSetTextColor.Call(hdc, colour)
		u, _ := syscall.UTF16FromString(text)
		r := rect{padX, y, 4000, y + h}
		pDrawText.Call(hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&r)), dtNoPrefix)
		y += h + lineGap
	}
}

func wndProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	l := current
	switch m {
	case wmTimer:
		if l != nil {
			l.refresh()
		}
		return 0
	case wmPaint:
		if l != nil {
			l.paint()
			return 0
		}
	case wmClose:
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(m), wp, lp)
	return r
}

func run(ctx context.Context, src Source) error {
	ready := make(chan error, 1)
	go func() {
		// A window belongs to the thread that made it, and so does its message loop.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		inst, _, _ := pGetModuleHandle.Call(0)
		name, _ := syscall.UTF16PtrFromString("MpcOverlay")
		wc := wndClassEx{wndProc: syscall.NewCallback(wndProc), instance: inst, className: name}
		wc.size = uint32(unsafe.Sizeof(wc))
		if atom, _, err := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
			ready <- errors.New("could not register the label window: " + err.Error())
			return
		}
		hwnd, _, err := pCreateWindowEx.Call(
			wsExLayered|wsExTransparent|wsExTopmost|wsExToolWindow|wsExNoActivate,
			uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), wsPopup,
			0, 12, 300, 60, 0, 0, inst, 0)
		if hwnd == 0 {
			ready <- errors.New("could not create the label window: " + err.Error())
			return
		}
		bg, _, _ := pCreateSolidBrush.Call(rgb(0x1c, 0x18, 0x14))
		l := &label{src: src, hwnd: hwnd, big: font(-22, 700), small: font(-15, 400), bg: bg, shown: "\x00"}
		current = l
		pSetLayered.Call(hwnd, 0, 225, lwaAlpha)
		l.refresh()
		pShowWindow.Call(hwnd, swShowNoActive)
		pSetTimer.Call(hwnd, 1, 1000, 0)
		ready <- nil

		go func() {
			<-ctx.Done()
			pPostMessage.Call(hwnd, wmClose, 0, 0)
		}()
		var m msg
		for {
			ok, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(ok) <= 0 {
				return
			}
			pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	return <-ready
}
