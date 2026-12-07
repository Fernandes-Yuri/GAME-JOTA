package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

type AppContext struct {
	Type   string `json:"type"`
	App    string `json:"app"`
	Title  string `json:"title"`
	Window uint64 `json:"window"`
}

func classifyContext(title string, window uint64) AppContext {
	app := "desktop"
	lower := strings.ToLower(title)
	for _, item := range []struct {
		app   string
		names []string
	}{
		{"browser", []string{"chrome", "edge", "firefox", "brave", "opera"}}, {"roblox", []string{"roblox"}}, {"emulator", []string{"pcsx2", "rpcs3", "ppsspp", "dolphin"}},
	} {
		for _, name := range item.names {
			if strings.Contains(lower, name) {
				app = item.app
				break
			}
		}
		if app != "desktop" {
			break
		}
	}
	runes := []rune(title)
	if len(runes) > 100 {
		runes = runes[:100]
	}
	return AppContext{"context", app, string(runes), window}
}
func (s *ControllerServer) tap(key string) {
	s.injector.SendKey(key, true)
	s.injector.SendKey(key, false)
}
func (s *ControllerServer) combo(name string) {
	key := map[string]string{"alt_tab": "Tab", "alt_enter": "Return"}[name]
	if key == "" {
		return
	}
	s.injector.SendKey("Alt_L", true)
	s.tap(key)
	s.injector.SendKey("Alt_L", false)
}
func (s *ControllerServer) endDrag() {
	s.mu.Lock()
	s.dragGeneration++
	defer s.mu.Unlock()
	if s.dragTimer != nil {
		s.dragTimer.Stop()
	}
	if s.injector.IsButtonHeld("3") {
		s.injector.SendMouseBtn("3", false)
	}
}
func (s *ControllerServer) handleAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if s.token != "" && r.Header.Get("Authorization") != "Bearer "+s.token {
		http.Error(w, "Unauthorized", 401)
		return
	}
	if r.URL.Path == "/api/apps" {
		if r.Method != "GET" {
			http.Error(w, "Method not allowed", 405)
			return
		}
		json.NewEncoder(w).Encode([]map[string]any{{"id": "roblox", "name": "Roblox", "enabled": true}, {"id": "browser_poki", "name": "Poki", "enabled": true}, {"id": "cloud", "name": "Nuvem · em breve", "enabled": false}})
		return
	}
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", 405)
		return
	}
	var body struct {
		ID     string `json:"id"`
		Action string `json:"action"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil {
		http.Error(w, "Invalid JSON", 400)
		return
	}
	var err error
	if r.URL.Path == "/api/launch" {
		if body.ID != "roblox" && body.ID != "browser_poki" {
			http.Error(w, "Unknown app", 400)
			return
		}
		err = s.injector.Launch(body.ID)
	} else {
		if body.Action != "close_app" && body.Action != "shutdown" && body.Action != "reboot" {
			http.Error(w, "Unknown action", 400)
			return
		}
		err = s.injector.System(body.Action)
	}
	if err != nil {
		http.Error(w, err.Error(), 503)
		return
	}
	json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}
