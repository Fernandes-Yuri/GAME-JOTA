package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

type DynamicButton struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Sub   string `json:"sub"`
}

type ButtonPreset struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	TopBtn   DynamicButton   `json:"top_btn"`
	LeftBtn  DynamicButton   `json:"left_btn"`
	RightBtn DynamicButton   `json:"right_btn"`
	Extras   []DynamicButton `json:"extras"`
}

type presetDiskState struct {
	Active    ButtonPreset            `json:"active"`
	ByPlaceID map[string]ButtonPreset `json:"by_place_id"`
}

var builtinPresets = map[string]ButtonPreset{
	"default": {
		ID:       "default",
		Name:     "Padrão",
		TopBtn:   DynamicButton{Key: "q", Label: "DASH", Sub: "Q"},
		LeftBtn:  DynamicButton{Key: "Shift_L", Label: "CORRER", Sub: "SHIFT"},
		RightBtn: DynamicButton{Key: "e", Label: "AÇÃO", Sub: "E"},
		Extras: []DynamicButton{
			{Key: "f", Label: "F", Sub: "F"},
			{Key: "r", Label: "R", Sub: "R"},
			{Key: "1", Label: "1", Sub: "ITEM"},
			{Key: "2", Label: "2", Sub: "ITEM"},
		},
	},
	"fight": {
		ID:       "fight",
		Name:     "Luta",
		TopBtn:   DynamicButton{Key: "j", Label: "GOLPE", Sub: "J"},
		LeftBtn:  DynamicButton{Key: "l", Label: "ESP", Sub: "L"},
		RightBtn: DynamicButton{Key: "k", Label: "CHUTE", Sub: "K"},
		Extras: []DynamicButton{
			{Key: "q", Label: "Q", Sub: "DASH"},
			{Key: "f", Label: "F", Sub: "DEF"},
			{Key: "Shift_L", Label: "SHIFT", Sub: "CORRER"},
			{Key: "e", Label: "E", Sub: "AÇÃO"},
		},
	},
	"powers": {
		ID:       "powers",
		Name:     "Poderes",
		TopBtn:   DynamicButton{Key: "z", Label: "PODER", Sub: "Z"},
		LeftBtn:  DynamicButton{Key: "x", Label: "PODER", Sub: "X"},
		RightBtn: DynamicButton{Key: "c", Label: "PODER", Sub: "C"},
		Extras: []DynamicButton{
			{Key: "v", Label: "V", Sub: "PODER"},
			{Key: "f", Label: "F", Sub: "VOAR"},
			{Key: "q", Label: "Q", Sub: "DASH"},
			{Key: "1", Label: "1", Sub: "ITEM"},
		},
	},
	"items": {
		ID:       "items",
		Name:     "Itens",
		TopBtn:   DynamicButton{Key: "1", Label: "ITEM 1", Sub: "1"},
		LeftBtn:  DynamicButton{Key: "2", Label: "ITEM 2", Sub: "2"},
		RightBtn: DynamicButton{Key: "3", Label: "ITEM 3", Sub: "3"},
		Extras: []DynamicButton{
			{Key: "4", Label: "4", Sub: "ITEM"},
			{Key: "q", Label: "Q", Sub: "DASH"},
			{Key: "f", Label: "F", Sub: "F"},
			{Key: "e", Label: "E", Sub: "AÇÃO"},
		},
	},
}

var builtinPresetOrder = []string{"default", "fight", "powers", "items"}

// Known popular Roblox experiences mapped to sensible default presets.
var knownRobloxPlaces = map[string]string{
	"2753915549": "powers", // Blox Fruits First Sea
	"4442272183": "powers", // Blox Fruits Second Sea
	"7449423635": "powers", // Blox Fruits Third Sea
	"4924922222": "default",
	"920587237":  "default",
}

var (
	rePlaceIDKV   = regexp.MustCompile(`(?i)\bplace[_\s-]?id\s*[:=]\s*(\d{5,15})`)
	reJoiningGame = regexp.MustCompile(`(?i)joining game ['"]?[a-f0-9-]+['"]?\s+place\s+(\d{5,15})`)
)

func normalizeDynamicKey(raw string) (string, bool) {
	k := strings.TrimSpace(raw)
	if k == "" {
		return "", false
	}
	lower := strings.ToLower(k)
	switch lower {
	case "space", "espaco", "espaço":
		return "space", true
	case "enter", "return":
		return "Return", true
	case "esc", "escape":
		return "Escape", true
	case "tab":
		return "Tab", true
	case "shift", "shift_l":
		return "Shift_L", true
	case "ctrl", "control", "control_l":
		return "Control_L", true
	case "up":
		return "Up", true
	case "down":
		return "Down", true
	case "left":
		return "Left", true
	case "right":
		return "Right", true
	}
	if len(lower) == 1 {
		ch := lower[0]
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') {
			return lower, true
		}
	}
	return "", false
}

func makeDynamicButton(rawKey, label string) (DynamicButton, bool) {
	key, ok := normalizeDynamicKey(rawKey)
	if !ok {
		return DynamicButton{}, false
	}
	sub := strings.ToUpper(key)
	switch key {
	case "Shift_L":
		sub = "SHIFT"
	case "Control_L":
		sub = "CTRL"
	case "Return":
		sub = "ENTER"
	case "Escape":
		sub = "ESC"
	case "space":
		sub = "ESPAÇO"
	}
	lbl := strings.ToUpper(strings.TrimSpace(label))
	if lbl == "" {
		lbl = sub
	}
	if len([]rune(lbl)) > 7 {
		lbl = string([]rune(lbl)[:7])
	}
	return DynamicButton{Key: key, Label: lbl, Sub: sub}, true
}

type RobloxPresetStore struct {
	mu             sync.Mutex
	path           string
	logDirs        []string
	active         ButtonPreset
	byPlaceID      map[string]ButtonPreset
	currentPlaceID string
}

func defaultRobloxLogDirs() []string {
	var dirs []string
	if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
		dirs = append(dirs, filepath.Join(localApp, "Roblox", "logs"))
		if matches, err := filepath.Glob(filepath.Join(localApp, "Packages", "ROBLOXCORPORATION*", "LocalState", "logs")); err == nil {
			dirs = append(dirs, matches...)
		}
	}
	return dirs
}

func NewRobloxPresetStore(path string, logDirs []string) *RobloxPresetStore {
	if logDirs == nil {
		logDirs = defaultRobloxLogDirs()
	}
	s := &RobloxPresetStore{
		path:      path,
		logDirs:   logDirs,
		active:    builtinPresets["default"],
		byPlaceID: make(map[string]ButtonPreset),
	}
	s.loadLocked()
	return s
}

func (s *RobloxPresetStore) loadLocked() {
	if s.path == "" {
		return
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var disk presetDiskState
	if err := json.Unmarshal(data, &disk); err != nil {
		return
	}
	if disk.Active.ID != "" && disk.Active.TopBtn.Key != "" {
		if disk.Active.LeftBtn.Key == "" {
			disk.Active.LeftBtn = builtinPresets["default"].LeftBtn
		}
		if disk.Active.RightBtn.Key == "" {
			disk.Active.RightBtn = builtinPresets["default"].RightBtn
		}
		s.active = disk.Active
	}
	if disk.ByPlaceID != nil {
		s.byPlaceID = disk.ByPlaceID
	}
}

func (s *RobloxPresetStore) saveLocked() {
	if s.path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(s.path), 0700)
	disk := presetDiskState{
		Active:    s.active,
		ByPlaceID: s.byPlaceID,
	}
	if data, err := json.MarshalIndent(disk, "", "  "); err == nil {
		_ = os.WriteFile(s.path, data, 0600)
	}
}

func (s *RobloxPresetStore) ActivePayload() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{
		"type":     "button_preset",
		"preset":   s.active,
		"place_id": s.currentPlaceID,
	}
}

func (s *RobloxPresetStore) SelectPreset(id string) (ButtonPreset, bool) {
	p, ok := builtinPresets[strings.ToLower(strings.TrimSpace(id))]
	if !ok {
		return ButtonPreset{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active = p
	if s.currentPlaceID != "" {
		s.byPlaceID[s.currentPlaceID] = p
	}
	s.saveLocked()
	return p, true
}

func (s *RobloxPresetStore) CyclePreset() ButtonPreset {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := 0
	for i, id := range builtinPresetOrder {
		if id == s.active.ID {
			idx = (i + 1) % len(builtinPresetOrder)
			break
		}
	}
	next := builtinPresets[builtinPresetOrder[idx]]
	s.active = next
	if s.currentPlaceID != "" {
		s.byPlaceID[s.currentPlaceID] = next
	}
	s.saveLocked()
	return next
}

func (s *RobloxPresetStore) ConfigureCustom(presetID, topKey, leftKey, rightKey string, extraKeys []string, name string) (ButtonPreset, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	base := s.active
	if presetID != "" {
		if bp, ok := builtinPresets[strings.ToLower(strings.TrimSpace(presetID))]; ok {
			base = bp
		}
	}
	changed := presetID != ""

	if topKey != "" {
		if btn, ok := makeDynamicButton(topKey, ""); ok {
			base.TopBtn = btn
			changed = true
		}
	}
	if leftKey != "" {
		if btn, ok := makeDynamicButton(leftKey, ""); ok {
			base.LeftBtn = btn
			changed = true
		}
	}
	if rightKey != "" {
		if btn, ok := makeDynamicButton(rightKey, ""); ok {
			base.RightBtn = btn
			changed = true
		}
	}
	if len(extraKeys) > 0 {
		extras := make([]DynamicButton, 0, 4)
		seen := make(map[string]bool)
		for _, raw := range extraKeys {
			if len(extras) >= 4 {
				break
			}
			if btn, ok := makeDynamicButton(raw, ""); ok && !seen[btn.Key] {
				seen[btn.Key] = true
				extras = append(extras, btn)
			}
		}
		if len(extras) > 0 {
			for _, old := range base.Extras {
				if len(extras) >= 4 {
					break
				}
				if !seen[old.Key] && old.Key != base.TopBtn.Key && old.Key != base.LeftBtn.Key && old.Key != base.RightBtn.Key {
					seen[old.Key] = true
					extras = append(extras, old)
				}
			}
			base.Extras = extras
			changed = true
		}
	}
	if !changed {
		return ButtonPreset{}, false
	}
	if strings.TrimSpace(name) != "" {
		base.Name = strings.TrimSpace(name)
		base.ID = "custom"
	} else if topKey != "" || leftKey != "" || rightKey != "" || len(extraKeys) > 0 {
		base.ID = "custom"
		if base.Name == "" || base.Name == "Padrão" {
			base.Name = "Custom"
		}
	}
	s.active = base
	if s.currentPlaceID != "" {
		s.byPlaceID[s.currentPlaceID] = base
	}
	s.saveLocked()
	return base, true
}

// DetectPlaceIDFromLogs scans the newest Roblox log file for the latest PlaceId.
func (s *RobloxPresetStore) DetectPlaceIDFromLogs() string {
	type fileEntry struct {
		path    string
		modTime int64
	}
	var candidates []fileEntry
	for _, dir := range s.logDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := strings.ToLower(e.Name())
			if !strings.HasSuffix(name, ".log") || strings.Contains(name, "crashhandler") {
				continue
			}
			if info, err := e.Info(); err == nil {
				candidates = append(candidates, fileEntry{
					path:    filepath.Join(dir, e.Name()),
					modTime: info.ModTime().UnixNano(),
				})
			}
		}
	}
	if len(candidates) == 0 {
		return ""
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].modTime > candidates[j].modTime
	})

	// Inspect tail of the newest log (last 256 KB max for speed on Celeron J1800)
	f, err := os.Open(candidates[0].path)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	const maxRead = 256 * 1024
	size := info.Size()
	start := int64(0)
	if size > maxRead {
		start = size - maxRead
	}
	buf := make([]byte, size-start)
	if _, err := f.ReadAt(buf, start); err != nil && len(buf) == 0 {
		return ""
	}
	return extractLatestPlaceID(string(buf))
}

func extractLatestPlaceID(logText string) string {
	last := ""
	for _, m := range reJoiningGame.FindAllStringSubmatch(logText, -1) {
		if len(m) >= 2 {
			last = m[1]
		}
	}
	if last != "" {
		return last
	}
	for _, m := range rePlaceIDKV.FindAllStringSubmatch(logText, -1) {
		if len(m) >= 2 {
			last = m[1]
		}
	}
	return last
}

// SyncDetectedPlace checks if the active Roblox PlaceId changed and switches preset if mapped.
func (s *RobloxPresetStore) SyncDetectedPlace() (ButtonPreset, string, bool) {
	placeID := s.DetectPlaceIDFromLogs()
	if placeID == "" {
		return ButtonPreset{}, "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if placeID == s.currentPlaceID {
		return s.active, placeID, false
	}
	s.currentPlaceID = placeID
	if saved, ok := s.byPlaceID[placeID]; ok {
		s.active = saved
		return saved, placeID, true
	}
	if knownID, ok := knownRobloxPlaces[placeID]; ok {
		if bp, ok2 := builtinPresets[knownID]; ok2 {
			s.active = bp
			return bp, placeID, true
		}
	}
	return s.active, placeID, false
}
