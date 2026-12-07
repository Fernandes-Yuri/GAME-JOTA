//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const (
	inputMouse    = 0
	inputKeyboard = 1

	mouseEventMove       = 0x0001
	mouseEventLeftDown   = 0x0002
	mouseEventLeftUp     = 0x0004
	mouseEventRightDown  = 0x0008
	mouseEventRightUp    = 0x0010
	mouseEventMiddleDown = 0x0020
	mouseEventMiddleUp   = 0x0040

	keyEventExtended = 0x0001
	keyEventKeyUp    = 0x0002
	keyEventScanCode = 0x0008
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	procSendInput           = user32.NewProc("SendInput")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procGetWindowTextW      = user32.NewProc("GetWindowTextW")

	kernel32              = syscall.NewLazyDLL("kernel32.dll")
	procGetCurrentProcess = kernel32.NewProc("GetCurrentProcess")
	procSetPriorityClass  = kernel32.NewProc("SetPriorityClass")
)

const highPriorityClass = 0x00000080

type mouseInput struct {
	dx          int32
	dy          int32
	mouseData   uint32
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

// Windows amd64 INPUT struct is 40 bytes: 4-byte type + 4-byte pad + 32-byte union.
type rawMouseInput struct {
	inputType uint32
	_         uint32
	mi        mouseInput
}

type rawKeybdInput struct {
	inputType uint32
	_         uint32
	ki        keybdInput
	_         [8]byte
}

type scanSpec struct {
	scan     uint16
	extended bool
}

// PS/2 Set 1 hardware scan codes (used by Windows SendInput + Roblox)
var keyScanMap = map[string]scanSpec{
	"F11":       {0x57, false},
	"F4":        {0x3e, false},
	"Escape":    {0x01, false},
	"1":         {0x02, false},
	"2":         {0x03, false},
	"3":         {0x04, false},
	"4":         {0x05, false},
	"5":         {0x06, false},
	"6":         {0x07, false},
	"7":         {0x08, false},
	"8":         {0x09, false},
	"9":         {0x0A, false},
	"0":         {0x0B, false},
	"BackSpace": {0x0E, false},
	"Tab":       {0x0F, false},
	"q":         {0x10, false},
	"w":         {0x11, false},
	"e":         {0x12, false},
	"r":         {0x13, false},
	"t":         {0x14, false},
	"y":         {0x15, false},
	"u":         {0x16, false},
	"i":         {0x17, false},
	"o":         {0x18, false},
	"p":         {0x19, false},
	"Return":    {0x1C, false},
	"Control_L": {0x1D, false},
	"a":         {0x1E, false},
	"s":         {0x1F, false},
	"d":         {0x20, false},
	"f":         {0x21, false},
	"g":         {0x22, false},
	"h":         {0x23, false},
	"j":         {0x24, false},
	"k":         {0x25, false},
	"l":         {0x26, false},
	"Shift_L":   {0x2A, false},
	"z":         {0x2C, false},
	"x":         {0x2D, false},
	"c":         {0x2E, false},
	"v":         {0x2F, false},
	"b":         {0x30, false},
	"n":         {0x31, false},
	"m":         {0x32, false},
	"Shift_R":   {0x36, false},
	"Alt_L":     {0x38, false},
	"space":     {0x39, false},
	"Up":        {0x48, true},
	"Left":      {0x4B, true},
	"Right":     {0x4D, true},
	"Down":      {0x50, true},
}

type WinInputInjector struct {
	mu          sync.Mutex
	heldKeys    map[string]bool
	heldButtons map[string]bool
}

func NewInputInjector() InputInjector {
	return &WinInputInjector{
		heldKeys:    make(map[string]bool),
		heldButtons: make(map[string]bool),
	}
}

func sendKeybd(spec scanSpec, pressed bool) {
	flags := uint32(keyEventScanCode)
	if spec.extended {
		flags |= keyEventExtended
	}
	if !pressed {
		flags |= keyEventKeyUp
	}
	in := rawKeybdInput{
		inputType: inputKeyboard,
		ki: keybdInput{
			wScan:   spec.scan,
			dwFlags: flags,
		},
	}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func sendMouse(dx, dy int32, flags uint32) {
	in := rawMouseInput{
		inputType: inputMouse,
		mi: mouseInput{
			dx:      dx,
			dy:      dy,
			dwFlags: flags,
		},
	}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func (w *WinInputInjector) SendKey(key string, pressed bool) bool {
	if vk, ok := virtualKeys[key]; ok {
		w.mu.Lock()
		defer w.mu.Unlock()
		if pressed {
			w.heldKeys[key] = true
		} else {
			delete(w.heldKeys, key)
		}
		SendVirtualKey(vk, pressed)
		return true
	}
	spec, ok := keyScanMap[key]
	if !ok {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if pressed {
		w.heldKeys[key] = true
	} else {
		delete(w.heldKeys, key)
	}
	sendKeybd(spec, pressed)
	return true
}

func (w *WinInputInjector) SendMouseMove(dx, dy int) bool {
	if dx > 200 {
		dx = 200
	} else if dx < -200 {
		dx = -200
	}
	if dy > 200 {
		dy = 200
	} else if dy < -200 {
		dy = -200
	}
	if dx == 0 && dy == 0 {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	sendMouse(int32(dx), int32(dy), mouseEventMove)
	return true
}

func (w *WinInputInjector) SendMouseBtn(button string, pressed bool) bool {
	var flag uint32
	switch button {
	case "1":
		if pressed {
			flag = mouseEventLeftDown
		} else {
			flag = mouseEventLeftUp
		}
	case "2":
		if pressed {
			flag = mouseEventMiddleDown
		} else {
			flag = mouseEventMiddleUp
		}
	case "3":
		if pressed {
			flag = mouseEventRightDown
		} else {
			flag = mouseEventRightUp
		}
	default:
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if pressed {
		w.heldButtons[button] = true
	} else {
		delete(w.heldButtons, button)
	}
	sendMouse(0, 0, flag)
	return true
}

func (w *WinInputInjector) IsButtonHeld(button string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.heldButtons[button]
}

func (w *WinInputInjector) ElevateProcessPriority() {
	h, _, _ := procGetCurrentProcess.Call()
	if h != 0 {
		procSetPriorityClass.Call(h, highPriorityClass)
	}
}

func (w *WinInputInjector) IsRobloxForeground() bool {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return false
	}
	var buf [256]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return false
	}
	title := strings.ToLower(strings.TrimSpace(syscall.UTF16ToString(buf[:n])))
	if !strings.Contains(title, "roblox") {
		return false
	}
	if exe, err := foregroundExe(); err == nil {
		switch exe {
		case "robloxplayerbeta.exe", "windows10universal.exe":
			return true
		case "applicationframehost.exe":
			return title == "roblox"
		default:
			return false
		}
	}
	return title == "roblox"
}

func (w *WinInputInjector) SendText(text string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	chars := []rune(text)
	if len(chars) > 1024 {
		chars = chars[:1024]
	}
	sent := 0
	for _, unit := range utf16.Encode(chars) {
		for _, flags := range []uint32{0x0004, 0x0004 | keyEventKeyUp} {
			in := rawKeybdInput{inputType: inputKeyboard, ki: keybdInput{wScan: unit, dwFlags: flags}}
			n, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
			if n == 1 {
				sent++
			}
		}
	}
	return sent / 2
}

func (w *WinInputInjector) ReleaseAll() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for k := range w.heldKeys {
		if vk, ok := virtualKeys[k]; ok {
			SendVirtualKey(vk, false)
		}
		if spec, ok := keyScanMap[k]; ok {
			sendKeybd(spec, false)
		}
		delete(w.heldKeys, k)
	}
	for b := range w.heldButtons {
		switch b {
		case "1":
			sendMouse(0, 0, mouseEventLeftUp)
		case "2":
			sendMouse(0, 0, mouseEventMiddleUp)
		case "3":
			sendMouse(0, 0, mouseEventRightUp)
		}
		delete(w.heldButtons, b)
	}
}

var virtualKeys = map[string]uint16{"Win": 0x5b, "VolUp": 0xaf, "VolDown": 0xae, "VolMute": 0xad}

func SendVirtualKey(vk uint16, pressed bool) {
	flags := uint32(0)
	if !pressed {
		flags = keyEventKeyUp
	}
	in := rawKeybdInput{inputType: inputKeyboard, ki: keybdInput{wVk: vk, dwFlags: flags}}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}
func (w *WinInputInjector) SendWheel(delta int) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	in := rawMouseInput{inputType: inputMouse, mi: mouseInput{mouseData: uint32(int32(delta)), dwFlags: 0x0800}}
	n, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	return n == 1
}
func (w *WinInputInjector) Foreground() AppContext {
	hwnd, _, _ := procGetForegroundWindow.Call()
	var buf [512]uint16
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return classifyContext(syscall.UTF16ToString(buf[:]), uint64(hwnd))
}
func foregroundExe() (string, error) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	var pid uint32
	user32.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	handle, _, err := kernel32.NewProc("OpenProcess").Call(0x1000, 0, uintptr(pid))
	if handle == 0 {
		return "", err
	}
	defer kernel32.NewProc("CloseHandle").Call(handle)
	var buf [1024]uint16
	size := uint32(len(buf))
	ok, _, err := kernel32.NewProc("QueryFullProcessImageNameW").Call(handle, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return "", err
	}
	return strings.ToLower(filepath.Base(syscall.UTF16ToString(buf[:size]))), nil
}
func startApp(path string, args ...string) error {
	cmd := exec.Command(path, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
func (w *WinInputInjector) Launch(id string) error {
	switch id {
	case "roblox":
		// Starting inside the scheduled interactive task inherits its desktop/session.
		root := filepath.Join(os.Getenv("LOCALAPPDATA"), "Roblox", "Versions")
		var newest string
		var modified time.Time
		for _, name := range []string{"RobloxPlayerBeta.exe", "RobloxPlayerLauncher.exe"} {
			matches, _ := filepath.Glob(filepath.Join(root, "*", name))
			for _, path := range matches {
				if info, err := os.Stat(path); err == nil && info.ModTime().After(modified) {
					newest = path
					modified = info.ModTime()
				}
			}
		}
		if newest != "" {
			if err := startApp(newest); err != nil {
				return err
			}
		} else {
			opened := false
			home := os.Getenv("USERPROFILE")
			for _, lnk := range []string{
				filepath.Join(home, "Desktop", "Roblox.lnk"),
				filepath.Join(home, "Desktop", "Roblox Player.lnk"),
			} {
				if _, err := os.Stat(lnk); err == nil {
					if err := shellOpen(lnk); err == nil {
						opened = true
						break
					}
				}
			}
			if !opened {
				if err := shellOpen(`shell:AppsFolder\ROBLOXCORPORATION.ROBLOX_55nm5eh3cm0pr!App`); err != nil {
					if err2 := shellOpen("roblox-player:"); err2 != nil {
						return err2
					}
				}
			}
		}
		go focusRoblox()
		return nil
	case "browser_poki":
		for _, root := range []string{os.Getenv("LOCALAPPDATA"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
			for _, rel := range []string{
				"BraveSoftware/Brave-Browser/Application/brave.exe",
				"Microsoft/Edge/Application/msedge.exe",
				"Google/Chrome/Application/chrome.exe",
			} {
				path := filepath.Join(root, filepath.FromSlash(rel))
				if _, err := os.Stat(path); err == nil {
					return startApp(path, "--app=https://poki.com/br", "--start-maximized")
				}
			}
		}
		return fmt.Errorf("Brave, Edge ou Chrome não encontrado")
	}
	return fmt.Errorf("Unknown app")
}
func shellOpen(target string) error {
	verb, _ := syscall.UTF16PtrFromString("open")
	value, _ := syscall.UTF16PtrFromString(target)
	n, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(value)), 0, 0, 1)
	if n <= 32 {
		return fmt.Errorf("Falha ao abrir app (%d)", n)
	}
	return nil
}

var robloxWindowCallback = syscall.NewCallback(func(hwnd, param uintptr) uintptr {
	var buf [256]uint16
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if strings.Contains(strings.ToLower(syscall.UTF16ToString(buf[:])), "roblox") {
		user32.NewProc("ShowWindow").Call(hwnd, 9)
		user32.NewProc("SetForegroundWindow").Call(hwnd)
		*(*bool)(unsafe.Pointer(param)) = true
		return 0
	}
	return 1
})

func focusRoblox() {
	for attempt := 0; attempt < 20; attempt++ {
		found := false
		user32.NewProc("EnumWindows").Call(robloxWindowCallback, uintptr(unsafe.Pointer(&found)))
		if found {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}
func (w *WinInputInjector) System(action string) error {
	switch action {
	case "close_app":
		name, err := foregroundExe()
		if err != nil {
			return err
		}
		self, _ := os.Executable()
		if name == "explorer.exe" || name == "game-jota-win.exe" || strings.EqualFold(name, filepath.Base(self)) {
			return fmt.Errorf("Janela protegida")
		}
		w.SendKey("Alt_L", true)
		w.SendKey("F4", true)
		w.SendKey("F4", false)
		w.SendKey("Alt_L", false)
		return nil
	case "shutdown":
		return startApp("shutdown.exe", "/s", "/t", "3")
	case "reboot":
		return startApp("shutdown.exe", "/r", "/t", "3")
	}
	return fmt.Errorf("Unknown action")
}
