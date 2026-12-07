//go:build !windows

package main

import (
	"strings"
	"sync"
)

var (
	stubOverlayMu   sync.Mutex
	stubOverlayWord string
)

func ShowSpellingOverlay(word string) {
	stubOverlayMu.Lock()
	stubOverlayWord = strings.ToUpper(strings.TrimSpace(word))
	stubOverlayMu.Unlock()
}

func HideSpellingOverlay() {
	stubOverlayMu.Lock()
	stubOverlayWord = ""
	stubOverlayMu.Unlock()
}

func getStubSpellingOverlayWord() string {
	stubOverlayMu.Lock()
	defer stubOverlayMu.Unlock()
	return stubOverlayWord
}
