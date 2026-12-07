//go:build !windows

package main

import (
	"bufio"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRedirectAndStatusAndInput(t *testing.T) {
	mock := NewInputInjector().(*MockInputInjector)
	srv := NewControllerServer(mock, "test-token", true)

	// 1) GET / redirects to /?token=test-token
	req := httptest.NewRequest("GET", "/", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/?token=test-token" {
		t.Fatalf("expected 302 to /?token=test-token, got %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// 2) GET /api/status returns RUNNING
	req = httptest.NewRequest("GET", "/api/status", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "windows_direct") {
		t.Fatalf("unexpected status response: %d %s", rec.Code, rec.Body.String())
	}

	// 2b) GET /static/style.css returns 200 OK
	req = httptest.NewRequest("GET", "/static/style.css", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /static/style.css, got %d", rec.Code)
	}

	// 2c) GET /controller redirects to /?token=test-token (PWA manifest start_url)
	req = httptest.NewRequest("GET", "/controller", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/?token=test-token" {
		t.Fatalf("expected 302 for /controller, got %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// 3) Key + mouse_move: normal Windows move does NOT hold right button
	pong := srv.handlePayload(map[string]any{"type": "ping", "ts": float64(42)})
	if pong == nil || pong["type"] != "pong" {
		t.Fatalf("expected pong reply, got %#v", pong)
	}
	srv.handlePayload(map[string]any{"type": "key", "key": "w", "pressed": true})
	srv.handlePayload(map[string]any{"type": "mouse_move", "dx": float64(10), "dy": float64(-5)})
	if mock.IsButtonHeld("3") {
		t.Fatalf("expected Windows mouse_move without right_drag NOT to hold right mouse button")
	}

	// 4) mouse_move with right_drag=true (Roblox 3D camera) holds right mouse button
	srv.handlePayload(map[string]any{"type": "mouse_move", "dx": float64(10), "dy": float64(-5), "right_drag": true})
	if !mock.IsButtonHeld("3") {
		t.Fatalf("expected right mouse button held when right_drag=true")
	}
	mock.ReleaseAll()
	if mock.IsButtonHeld("3") {
		t.Fatalf("expected ReleaseAll to release right mouse button")
	}
}

func TestConsoleV2(t *testing.T) {
	m := NewInputInjector().(*MockInputInjector)
	s := NewControllerServer(m, "test", true)
	for _, path := range []string{"/?token=test", "/controller?token=test", "/static/controller.js", "/api/status"} {
		r := httptest.NewRecorder()
		s.ServeHTTP(r, httptest.NewRequest("GET", path, nil))
		if r.Code != 200 || !strings.Contains(r.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("%s: %d %v", path, r.Code, r.Header())
		}
	}
	s.handlePayload(map[string]any{"type": "camera_drag", "active": true})
	if !m.IsButtonHeld("3") {
		t.Fatal("drag not started")
	}
	s.handlePayload(map[string]any{"type": "camera_drag", "active": false})
	if m.IsButtonHeld("3") {
		t.Fatal("drag not released immediately")
	}
	// Ending drag when button 3 is NOT held must NOT send an orphaned RIGHTUP (opens Windows context menu)
	evBefore := len(m.Events)
	s.handlePayload(map[string]any{"type": "camera_drag", "active": false})
	if len(m.Events) != evBefore {
		t.Fatalf("unexpected orphaned mouse event on endDrag without held button 3: %v", m.Events[evBefore:])
	}
	s.handlePayload(map[string]any{"type": "mouse_wheel", "delta": float64(-120)})
	s.handlePayload(map[string]any{"type": "text", "text": "çãé @./-_?! 😀"})
	if !strings.Contains(strings.Join(m.Events, ","), "WHEEL,TXT:çãé @./-_?! 😀") {
		t.Fatal(m.Events)
	}
	s.handlePayload(map[string]any{"type": "fullscreen"})
	if !strings.Contains(strings.Join(m.Events, ","), "KD:F11,KU:F11") {
		t.Fatal(m.Events)
	}
	m.SendKey("w", true)
	m.SendMouseBtn("1", true)
	s.handlePayload(map[string]any{"type": "release_all"})
	if len(m.heldKeys) != 0 || len(m.heldButtons) != 0 {
		t.Fatal("held inputs remain")
	}
}
func TestContext(t *testing.T) {
	for title, app := range map[string]string{"Roblox": "roblox", "Roblox - Microsoft Edge": "browser", "PCSX2": "emulator", "RPCS3": "emulator", "PPSSPP": "emulator", "Dolphin": "emulator", "Google Chrome": "browser", "Microsoft Edge": "browser", "Firefox": "browser", "Notes": "desktop"} {
		ctx := classifyContext(title, 42)
		if ctx.Type != "context" || ctx.App != app || ctx.Window != 42 || ctx.Title != title {
			t.Fatalf("%+v", ctx)
		}
	}
}
func TestLauncherAPI(t *testing.T) {
	m := NewInputInjector().(*MockInputInjector)
	s := NewControllerServer(m, "test", true)
	for _, tc := range []struct {
		path, method, body, auth string
		status                   int
	}{
		{"/api/apps", "GET", "", "", 401},
		{"/api/apps", "GET", "", "Bearer test", 200},
		{"/api/launch", "POST", `{"id":"roblox"}`, "Bearer test", 200},
		{"/api/launch", "POST", `{"id":"browser_poki"}`, "Bearer test", 200},
		{"/api/launch", "POST", `{"id":"cmd.exe"}`, "Bearer test", 400},
		{"/api/launch", "POST", `{"id":"cloud"}`, "Bearer test", 400},
		{"/api/launch", "GET", "", "Bearer test", 405},
		{"/api/system", "POST", `{"action":"close_app"}`, "Bearer test", 200},
		{"/api/system", "POST", `{"action":"arbitrary"}`, "Bearer test", 400},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Authorization", tc.auth)
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("%+v: %d %s", tc, rec.Code, rec.Body.String())
		}
		if tc.path == "/api/apps" && rec.Code == 200 && !strings.Contains(rec.Body.String(), "browser_poki") {
			t.Fatal(rec.Body.String())
		}
	}
	if strings.Join(m.Events, ",") != "LAUNCH:roblox,LAUNCH:browser_poki,SYSTEM:close_app" {
		t.Fatal(m.Events)
	}
}

func TestWebSocketContextAndDisconnectRelease(t *testing.T) {
	m := NewInputInjector().(*MockInputInjector)
	server := httptest.NewServer(NewControllerServer(m, "test", true))
	defer server.Close()
	conn, err := net.Dial("tcp", strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	_, err = conn.Write([]byte("GET /ws/controller?token=test HTTP/1.1\r\nHost: localhost\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, nil)
	if err != nil || response.StatusCode != 101 {
		t.Fatalf("handshake: %v %v", response, err)
	}
	opcode, data, err := readWSFrame(reader)
	if err != nil || opcode != 1 {
		t.Fatalf("frame: %d %s %v", opcode, data, err)
	}
	var ctx AppContext
	if err = json.Unmarshal(data, &ctx); err != nil || ctx.Type != "context" || ctx.App != "roblox" {
		t.Fatalf("context: %s %v", data, err)
	}
	m.SendKey("w", true)
	m.SendMouseBtn("1", true)
	conn.Close()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		released := len(m.heldKeys) == 0 && len(m.heldButtons) == 0
		m.mu.Unlock()
		if released {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("disconnect did not release input")
}

func TestDragSafetyTimeout(t *testing.T) {
	m := NewInputInjector().(*MockInputInjector)
	s := NewControllerServer(m, "test", true)
	s.handlePayload(map[string]any{"type": "camera_drag", "active": true})
	deadline := time.Now().Add(time.Second)
	for m.IsButtonHeld("3") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if m.IsButtonHeld("3") {
		t.Fatal("safety timer failed")
	}
}
