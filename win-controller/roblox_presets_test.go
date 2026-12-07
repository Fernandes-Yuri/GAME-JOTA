package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRobloxPresetStoreAndLogDetection(t *testing.T) {
	tmp := t.TempDir()
	logDir := filepath.Join(tmp, "logs")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}
	storePath := filepath.Join(tmp, "roblox-presets.json")

	// Write a realistic Roblox log with Blox Fruits PlaceId
	logPath := filepath.Join(logDir, "2.749.0_Player_last.log")
	logContent := "2026-12-07T15:00:00Z [FLog::Output] ! Joining game 'abc-123' place 2753915549 at 1.2.3.4\n"
	if err := os.WriteFile(logPath, []byte(logContent), 0644); err != nil {
		t.Fatal(err)
	}

	store := NewRobloxPresetStore(storePath, []string{logDir})

	// 1) Auto-detects Blox Fruits -> switches to "powers"
	p, pid, changed := store.SyncDetectedPlace()
	if !changed || pid != "2753915549" || p.ID != "powers" {
		t.Fatalf("expected auto powers preset for Blox Fruits, got changed=%v pid=%q preset=%+v", changed, pid, p)
	}

	// 2) Customize 3 diamond buttons (J, L, K) + extras while in that game -> saved per PlaceId
	custom, ok := store.ConfigureCustom("", "j", "l", "k", []string{"q", "f", "1", "2"}, "Luta J/L/K")
	if !ok || custom.TopBtn.Key != "j" || custom.LeftBtn.Key != "l" || custom.RightBtn.Key != "k" || custom.Extras[0].Key != "q" {
		t.Fatalf("unexpected custom preset: %+v", custom)
	}

	// 3) Reload from disk and verify PlaceId memory restores all 3 diamond buttons + extras
	store2 := NewRobloxPresetStore(storePath, []string{logDir})
	p2, pid2, changed2 := store2.SyncDetectedPlace()
	if !changed2 || pid2 != "2753915549" || p2.TopBtn.Key != "j" || p2.LeftBtn.Key != "l" || p2.RightBtn.Key != "k" {
		t.Fatalf("expected persisted custom preset on reload, got changed=%v pid=%q preset=%+v", changed2, pid2, p2)
	}
}
