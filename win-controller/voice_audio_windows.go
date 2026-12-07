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
	"unsafe"
)

var (
	winmm              = syscall.NewLazyDLL("winmm.dll")
	procMciSendStringW = winmm.NewProc("mciSendStringW")
	audioMu            sync.Mutex
)

func mciCommand(cmd string) error {
	p, err := syscall.UTF16PtrFromString(cmd)
	if err != nil {
		return err
	}
	r, _, _ := procMciSendStringW.Call(uintptr(unsafe.Pointer(p)), 0, 0, 0)
	if r != 0 {
		return fmt.Errorf("mci error %d for %q", r, cmd)
	}
	return nil
}

// playMP3OnTV plays an MP3 buffer on the default Windows audio output (HDMI TV)
// without creating any window or stealing focus from Roblox.
func playMP3OnTV(mp3Data []byte) error {
	audioMu.Lock()
	defer audioMu.Unlock()

	tmpFile, err := os.CreateTemp("", "game-jota-tts-*.mp3")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	if _, err := tmpFile.Write(mp3Data); err != nil {
		tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}

	absPath, err := filepath.Abs(tmpPath)
	if err != nil {
		absPath = tmpPath
	}
	_ = mciCommand("close gjtts")
	if err := mciCommand(fmt.Sprintf(`open "%s" type mpegvideo alias gjtts`, absPath)); err != nil {
		return err
	}
	defer mciCommand("close gjtts")
	return mciCommand("play gjtts wait")
}

// speakOfflineSAPI uses Windows built-in System.Speech as offline fallback without showing a console window.
func speakOfflineSAPI(text string) error {
	audioMu.Lock()
	defer audioMu.Unlock()

	clean := strings.ReplaceAll(text, "'", " ")
	clean = strings.ReplaceAll(clean, "\n", " ")
	script := fmt.Sprintf(
		`Add-Type -AssemblyName System.Speech; $s = New-Object System.Speech.Synthesis.SpeechSynthesizer; $s.Rate = 1; $s.Speak('%s')`,
		clean,
	)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-WindowStyle", "Hidden", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd.Run()
}
