//go:build windows

package main

import (
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

var (
	gdi32                         = syscall.NewLazyDLL("gdi32.dll")
	procRegisterClassExW          = user32.NewProc("RegisterClassExW")
	procCreateWindowExW           = user32.NewProc("CreateWindowExW")
	procDefWindowProcW            = user32.NewProc("DefWindowProcW")
	procGetMessageW               = user32.NewProc("GetMessageW")
	procTranslateMessage          = user32.NewProc("TranslateMessage")
	procDispatchMessageW          = user32.NewProc("DispatchMessageW")
	procPostMessageW              = user32.NewProc("PostMessageW")
	procShowWindow                = user32.NewProc("ShowWindow")
	procSetWindowPos              = user32.NewProc("SetWindowPos")
	procSetLayeredWindowAttrs     = user32.NewProc("SetLayeredWindowAttributes")
	procInvalidateRect            = user32.NewProc("InvalidateRect")
	procBeginPaint                = user32.NewProc("BeginPaint")
	procEndPaint                  = user32.NewProc("EndPaint")
	procFillRect                  = user32.NewProc("FillRect")
	procFrameRect                 = user32.NewProc("FrameRect")
	procDrawTextW                 = user32.NewProc("DrawTextW")
	procGetSystemMetrics          = user32.NewProc("GetSystemMetrics")
	procGetModuleHandleW          = kernel32.NewProc("GetModuleHandleW")
	procCreateSolidBrush          = gdi32.NewProc("CreateSolidBrush")
	procCreateFontW               = gdi32.NewProc("CreateFontW")
	procSelectObject              = gdi32.NewProc("SelectObject")
	procDeleteObject              = gdi32.NewProc("DeleteObject")
	procSetBkMode                 = gdi32.NewProc("SetBkMode")
	procSetTextColor              = gdi32.NewProc("SetTextColor")
)

const (
	wsPopup          = 0x80000000
	wsExTopmost      = 0x00000008
	wsExTransparent  = 0x00000020
	wsExToolWindow   = 0x00000080
	wsExLayered      = 0x00080000
	wsExNoActivate   = 0x08000000
	lwaAlpha         = 0x00000002
	swHide           = 0
	swShowNoActivate = 4
	swpNoMove        = 0x0002
	swpNoSize        = 0x0001
	swpNoActivate    = 0x0010
	swpShowWindow    = 0x0040
	wmPaint          = 0x000F
	wmEraseBkgnd     = 0x0014
	wmAppShowCard    = 0x8001
	wmAppHideCard    = 0x8002
	dtCenter         = 0x00000001
	dtVCenter        = 0x00000004
	dtSingleLine     = 0x00000020
	dtWordBreak      = 0x00000010
	smCxScreen       = 0
	smCyScreen       = 1
	bkTransparent    = 1
)

type wndClassExW struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type winRect struct {
	Left, Top, Right, Bottom int32
}

type paintStruct struct {
	Hdc        uintptr
	Erase      int32
	RcPaint    winRect
	Restore    int32
	IncUpdate  int32
	RgbReserve [32]byte
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	PtX     int32
	PtY     int32
}

var (
	overlayOnce sync.Once
	overlayMu   sync.Mutex
	overlayHwnd uintptr
	overlayWord string
	overlayW    int32 = 820
	overlayH    int32 = 148
)

func ensureSpellingOverlay() {
	overlayOnce.Do(func() {
		ready := make(chan struct{})
		go runSpellingOverlayLoop(ready)
		<-ready
	})
}

func runSpellingOverlayLoop(ready chan struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("GameJotaSpellingOverlay")

	wc := wndClassExW{
		Size:      uint32(unsafe.Sizeof(wndClassExW{})),
		WndProc:   syscall.NewCallback(spellingWndProc),
		Instance:  hInst,
		ClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	screenW, _, _ := procGetSystemMetrics.Call(smCxScreen)
	screenH, _, _ := procGetSystemMetrics.Call(smCyScreen)
	w := int32(820)
	if screenW > 0 {
		w = int32(screenW) * 62 / 100
		if w < 520 {
			w = 520
		}
		if w > 1100 {
			w = 1100
		}
	}
	h := int32(154)
	x := int32(0)
	if int32(screenW) > w {
		x = (int32(screenW) - w) / 2
	}
	y := int32(220)
	if int32(screenH) > h {
		y = (int32(screenH) - h) / 2
	}

	overlayMu.Lock()
	overlayW = w
	overlayH = h
	overlayMu.Unlock()

	exStyle := uintptr(wsExTopmost | wsExToolWindow | wsExNoActivate | wsExLayered | wsExTransparent)
	hwnd, _, _ := procCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(className)),
		0,
		wsPopup,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		0, 0, hInst, 0,
	)
	if hwnd != 0 {
		// Semi-transparent (~73% opacity) so the game/search stays visible underneath
		procSetLayeredWindowAttrs.Call(hwnd, 0, 185, lwaAlpha)
	}

	overlayMu.Lock()
	overlayHwnd = hwnd
	overlayMu.Unlock()
	close(ready)

	if hwnd == 0 {
		return
	}

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func spellingWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmAppShowCard:
		hwndTopmost := ^uintptr(0) // (HWND)-1
		procSetWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpShowWindow)
		procShowWindow.Call(hwnd, swShowNoActivate)
		procInvalidateRect.Call(hwnd, 0, 1)
		return 0
	case wmAppHideCard:
		procShowWindow.Call(hwnd, swHide)
		return 0
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			paintSpellingCard(hdc)
			procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		}
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func paintSpellingCard(hdc uintptr) {
	overlayMu.Lock()
	word := overlayWord
	w := overlayW
	h := overlayH
	overlayMu.Unlock()

	// Dark navy background (#0B1226 -> BGR 0x0026120B)
	bgBrush, _, _ := procCreateSolidBrush.Call(0x0026120B)
	fullRect := winRect{0, 0, w, h}
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&fullRect)), bgBrush)
	procDeleteObject.Call(bgBrush)

	// Bright cyan border (#38BDF8 -> BGR 0x00F8BD38)
	borderBrush, _, _ := procCreateSolidBrush.Call(0x00F8BD38)
	procFrameRect.Call(hdc, uintptr(unsafe.Pointer(&fullRect)), borderBrush)
	innerRect := winRect{1, 1, w - 1, h - 1}
	procFrameRect.Call(hdc, uintptr(unsafe.Pointer(&innerRect)), borderBrush)
	procDeleteObject.Call(borderBrush)

	procSetBkMode.Call(hdc, bkTransparent)
	face, _ := syscall.UTF16PtrFromString("Segoe UI")

	// Small top header label
	subFont, _, _ := procCreateFontW.Call(
		uintptr(^uint32(20)+1), 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)),
	)
	oldFont, _, _ := procSelectObject.Call(hdc, subFont)
	procSetTextColor.Call(hdc, 0x00F8BD38) // cyan
	subText, _ := syscall.UTF16FromString("ÍRIS · ESCREVA ASSIM")
	subRect := winRect{16, 12, w - 16, 40}
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&subText[0])), uintptr(len(subText)-1), uintptr(unsafe.Pointer(&subRect)), dtCenter|dtSingleLine)
	procSelectObject.Call(hdc, oldFont)
	procDeleteObject.Call(subFont)

	// Huge UPPERCASE word
	fontSize := uint32(74)
	runeCount := len([]rune(word))
	if runeCount > 18 {
		fontSize = 46
	} else if runeCount > 12 {
		fontSize = 58
	}
	mainFont, _, _ := procCreateFontW.Call(
		uintptr(^fontSize+1), 0, 0, 0, 800, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)),
	)
	oldFont2, _, _ := procSelectObject.Call(hdc, mainFont)
	procSetTextColor.Call(hdc, 0x00FFFFFF) // pure white
	mainText, _ := syscall.UTF16FromString(word)
	mainRect := winRect{20, 40, w - 20, h - 14}
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&mainText[0])), uintptr(len(mainText)-1), uintptr(unsafe.Pointer(&mainRect)), dtCenter|dtVCenter|dtSingleLine)
	procSelectObject.Call(hdc, oldFont2)
	procDeleteObject.Call(mainFont)
}

func ShowSpellingOverlay(word string) {
	word = strings.ToUpper(strings.TrimSpace(word))
	if word == "" {
		return
	}
	ensureSpellingOverlay()
	overlayMu.Lock()
	overlayWord = word
	hwnd := overlayHwnd
	overlayMu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmAppShowCard, 0, 0)
	}
}

func HideSpellingOverlay() {
	overlayMu.Lock()
	overlayWord = ""
	hwnd := overlayHwnd
	overlayMu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmAppHideCard, 0, 0)
	}
}
