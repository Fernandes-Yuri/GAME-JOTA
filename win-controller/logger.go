package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	maxLogFileBytes  = 512 * 1024 // 512 KB before rotating to .old
	maxLogRingLines  = 250
)

type RingFileLogger struct {
	mu      sync.Mutex
	path    string
	file    *os.File
	written int64
	lines   []string
	mirror  io.Writer
}

func NewRingFileLogger(path string, mirror io.Writer) *RingFileLogger {
	rl := &RingFileLogger{
		path:   path,
		lines:  make([]string, 0, maxLogRingLines),
		mirror: mirror,
	}
	if path != "" {
		_ = os.MkdirAll(filepath.Dir(path), 0755)
		if info, err := os.Stat(path); err == nil {
			rl.written = info.Size()
		}
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644); err == nil {
			rl.file = f
		}
	}
	return rl
}

func (rl *RingFileLogger) Write(p []byte) (int, error) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	text := strings.TrimRight(string(p), "\r\n")
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(rl.lines) >= maxLogRingLines {
			rl.lines = rl.lines[1:]
		}
		rl.lines = append(rl.lines, line)
	}

	if rl.file != nil {
		if rl.written+int64(len(p)) > maxLogFileBytes {
			_ = rl.file.Close()
			_ = os.Rename(rl.path, rl.path+".old")
			if f, err := os.OpenFile(rl.path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644); err == nil {
				rl.file = f
				rl.written = 0
			} else {
				rl.file = nil
			}
		}
		if rl.file != nil {
			n, _ := rl.file.Write(p)
			rl.written += int64(n)
		}
	}
	if rl.mirror != nil {
		_, _ = rl.mirror.Write(p)
	}
	return len(p), nil
}

func (rl *RingFileLogger) Tail(n int) []string {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if n <= 0 || n > len(rl.lines) {
		n = len(rl.lines)
	}
	out := make([]string, n)
	copy(out, rl.lines[len(rl.lines)-n:])
	return out
}

func (rl *RingFileLogger) Close() {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if rl.file != nil {
		_ = rl.file.Close()
		rl.file = nil
	}
}

func initAppLogger(logPath string) *RingFileLogger {
	rl := NewRingFileLogger(logPath, os.Stderr)
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)
	log.SetOutput(rl)
	log.Printf("[BOOT] Logger initialized (file=%s)", logPath)
	return rl
}

func formatLogTail(rl *RingFileLogger, n int) string {
	if rl == nil {
		return ""
	}
	lines := rl.Tail(n)
	if len(lines) == 0 {
		return "(sem logs ainda)\n"
	}
	return fmt.Sprintf("%s\n", strings.Join(lines, "\n"))
}
