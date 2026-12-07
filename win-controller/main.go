package main

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed pwa/*
var embeddedPWA embed.FS

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

type InputInjector interface {
	SendKey(key string, pressed bool) bool
	SendMouseMove(dx, dy int) bool
	SendMouseBtn(button string, pressed bool) bool
	IsButtonHeld(button string) bool
	ElevateProcessPriority()
	IsRobloxForeground() bool
	SendText(text string) int
	SendWheel(delta int) bool
	Foreground() AppContext
	Launch(id string) error
	System(action string) error
	ReleaseAll()
}

type ControllerServer struct {
	injector        InputInjector
	token           string
	robloxRightDrag bool
	startedAt       time.Time
	staticHandler   http.Handler

	mu             sync.Mutex
	activeClients  int
	dragTimer      *time.Timer
	dragGeneration uint64
}

func NewControllerServer(injector InputInjector, token string, robloxRightDrag bool) *ControllerServer {
	sub, err := fs.Sub(embeddedPWA, "pwa")
	if err != nil {
		log.Fatalf("failed to load embedded pwa: %v", err)
	}
	return &ControllerServer{
		injector:        injector,
		token:           token,
		robloxRightDrag: robloxRightDrag,
		startedAt:       time.Now(),
		staticHandler:   http.FileServer(http.FS(sub)),
	}
}

func (s *ControllerServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	switch r.URL.Path {
	case "/api/apps", "/api/launch", "/api/system":
		s.handleAPI(w, r)
		return
	case "/ws/controller":
		s.handleWS(w, r)
		return
	case "/api/status":
		s.mu.Lock()
		clients := s.activeClients
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")

		_ = json.NewEncoder(w).Encode(map[string]any{
			"state":   "RUNNING",
			"mode":    "windows_direct",
			"clients": clients,
		})
		return
	case "/", "/index.html", "/controller":
		if r.URL.Query().Get("token") == "" && s.token != "" {
			http.Redirect(w, r, "/?token="+url.QueryEscape(s.token), http.StatusFound)
			return
		}
		if r.URL.Path == "/controller" {
			r.URL.Path = "/"
		}
	}
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	if strings.HasPrefix(r.URL.Path, "/static/") {
		http.StripPrefix("/static/", s.staticHandler).ServeHTTP(w, r)
		return
	}
	s.staticHandler.ServeHTTP(w, r)
}

func (s *ControllerServer) handlePayload(payload map[string]any) map[string]any {
	evType, _ := payload["type"].(string)
	switch evType {
	case "ping":
		return map[string]any{
			"type":        "pong",
			"ts":          payload["ts"],
			"elapsed_sec": int(time.Since(s.startedAt).Seconds()),
		}
	case "release_all":
		s.endDrag()
		s.injector.ReleaseAll()
	case "camera_drag":
		active, _ := payload["active"].(bool)
		if !active {
			s.endDrag()
		} else if s.robloxRightDrag && s.injector.IsRobloxForeground() {
			s.injector.SendMouseBtn("3", true)
			s.scheduleRightDragRelease()
		}
	case "mouse_wheel":
		delta, _ := payload["delta"].(float64)
		if delta > 1200 {
			delta = 1200
		}
		if delta < -1200 {
			delta = -1200
		}
		s.injector.SendWheel(int(delta))
	case "fullscreen":
		app := s.injector.Foreground().App
		if app == "roblox" || app == "browser" {
			s.tap("F11")
		} else {
			s.combo("alt_enter")
		}
	case "combo":
		name, _ := payload["name"].(string)
		if name == "alt_f4" {
			_ = s.injector.System("close_app")
		} else {
			s.combo(name)
		}
	case "key":
		key, _ := payload["key"].(string)
		pressed, _ := payload["pressed"].(bool)
		s.injector.SendKey(key, pressed)
	case "mouse_move":
		dxF, _ := payload["dx"].(float64)
		dyF, _ := payload["dy"].(float64)
		rightDrag, _ := payload["right_drag"].(bool)
		dx := int(math.Round(dxF))
		dy := int(math.Round(dyF))
		if dx != 0 || dy != 0 {
			if s.robloxRightDrag && rightDrag && s.injector.IsRobloxForeground() {
				if !s.injector.IsButtonHeld("3") {
					s.injector.SendMouseBtn("3", true)
				}
				s.scheduleRightDragRelease()
			}
			s.injector.SendMouseMove(dx, dy)
		}
	case "mouse_btn":
		var btn string
		switch v := payload["button"].(type) {
		case string:
			btn = v
		case float64:
			btn = fmt.Sprintf("%d", int(v))
		default:
			btn = "1"
		}
		pressed, _ := payload["pressed"].(bool)
		s.injector.SendMouseBtn(btn, pressed)
	case "text":
		text, _ := payload["text"].(string)
		s.injector.SendText(text)
	}
	return nil
}

func (s *ControllerServer) scheduleRightDragRelease() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dragTimer != nil {
		s.dragTimer.Stop()
	}
	s.dragGeneration++
	generation := s.dragGeneration
	s.dragTimer = time.AfterFunc(250*time.Millisecond, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if generation != s.dragGeneration {
			return
		}
		if s.injector.IsButtonHeld("3") {
			s.injector.SendMouseBtn("3", false)
		}
	})
}

func writeWSFrame(w io.Writer, opcode byte, payload []byte) error {
	header := []byte{0x80 | opcode}
	n := len(payload)
	switch {
	case n < 126:
		header = append(header, byte(n))
	case n < 65536:
		header = append(header, 126, byte(n>>8), byte(n))
	default:
		var buf [8]byte
		binary.BigEndian.PutUint64(buf[:], uint64(n))
		header = append(header, 127)
		header = append(header, buf[:]...)
	}
	if _, err := w.Write(header); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func readWSFrame(r *bufio.Reader) (byte, []byte, error) {
	var head [2]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	opcode := head[0] & 0x0F
	masked := (head[1] & 0x80) != 0
	length := uint64(head[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	if length > 65536 {
		return 0, nil, fmt.Errorf("frame too large: %d", length)
	}
	var maskKey [4]byte
	if masked {
		if _, err := io.ReadFull(r, maskKey[:]); err != nil {
			return 0, nil, err
		}
	}
	data := make([]byte, length)
	if _, err := io.ReadFull(r, data); err != nil {
		return 0, nil, err
	}
	if masked {
		for i := range data {
			data[i] ^= maskKey[i%4]
		}
	}
	return opcode, data, nil
}

func (s *ControllerServer) handleWS(w http.ResponseWriter, r *http.Request) {
	reqToken := r.URL.Query().Get("token")
	if s.token != "" && reqToken != s.token {
		http.Error(w, "Invalid token", http.StatusForbidden)
		return
	}
	wsKey := r.Header.Get("Sec-WebSocket-Key")
	if wsKey == "" {
		http.Error(w, "Missing Sec-WebSocket-Key", http.StatusBadRequest)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "Hijacking unsupported", http.StatusInternalServerError)
		return
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return
	}
	defer conn.Close()

	sum := sha1.Sum([]byte(wsKey + wsGUID))
	accept := base64.StdEncoding.EncodeToString(sum[:])
	_, _ = rw.WriteString(
		"HTTP/1.1 101 Switching Protocols\r\n" +
			"Upgrade: websocket\r\n" +
			"Connection: Upgrade\r\n" +
			"Sec-WebSocket-Accept: " + accept + "\r\n\r\n",
	)
	if err := rw.Flush(); err != nil {
		return
	}

	s.mu.Lock()
	s.activeClients++
	active := s.activeClients
	s.mu.Unlock()
	log.Printf("Controller connected from %s (active=%d)", r.RemoteAddr, active)

	defer func() {
		s.mu.Lock()
		s.dragGeneration++
		if s.activeClients > 0 {
			s.activeClients--
		}
		if s.dragTimer != nil {
			s.dragTimer.Stop()
		}
		s.mu.Unlock()
		s.injector.ReleaseAll()
		log.Printf("Controller disconnected from %s (released held keys)", r.RemoteAddr)
	}()

	var writeMu sync.Mutex
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		var previous AppContext
		first := true
		for {
			ctx := s.injector.Foreground()
			if first || ctx != previous {
				first = false
				previous = ctx
				raw, _ := json.Marshal(ctx)
				writeMu.Lock()
				conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
				err := writeWSFrame(conn, 1, raw)
				writeMu.Unlock()
				if err != nil {
					conn.Close()
					return
				}
			}
			select {
			case <-done:
				return
			case <-ticker.C:
			}
		}
	}()
	for {
		conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		opcode, data, err := readWSFrame(rw.Reader)
		if err != nil {
			return
		}
		switch opcode {
		case 0x8: // Close
			return
		case 0x9: // Ping
			writeMu.Lock()
			conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
			err := writeWSFrame(conn, 0xA, data)
			writeMu.Unlock()
			if err != nil {
				return
			}
		case 0x1: // Text
			var payload map[string]any
			if err := json.Unmarshal(data, &payload); err != nil {
				continue
			}
			if reply := s.handlePayload(payload); reply != nil {
				raw, err := json.Marshal(reply)
				if err == nil {
					writeMu.Lock()
					conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
					err := writeWSFrame(conn, 0x1, raw)
					writeMu.Unlock()
					if err != nil {
						return
					}
				}
			}
		}
	}
}

func main() {
	host := flag.String("host", "0.0.0.0", "Listen host")
	port := flag.Int("port", 8787, "Listen port")
	token := flag.String("token", "", "Pairing token (random when omitted)")
	robloxRightDrag := flag.Bool("roblox-right-drag", true, "Hold right mouse button while dragging camera pad")
	flag.Parse()

	if *token == "" {
		root, err := os.UserConfigDir()
		if err != nil {
			log.Fatal(err)
		}
		dir := filepath.Join(root, "game-jota")
		if err = os.MkdirAll(dir, 0700); err != nil {
			log.Fatal(err)
		}
		path := filepath.Join(dir, "controller-token")
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			var secret [24]byte
			if _, err = rand.Read(secret[:]); err != nil {
				log.Fatal(err)
			}
			data = []byte(hex.EncodeToString(secret[:]))
			if err = os.WriteFile(path, data, 0600); err != nil {
				log.Fatal(err)
			}
		} else if err != nil {
			log.Fatal(err)
		}
		*token = strings.TrimSpace(string(data))
		if *token == "" {
			log.Fatal("Empty pairing token file")
		}
	}

	injector := NewInputInjector()
	injector.ElevateProcessPriority()
	defer injector.ReleaseAll()

	srv := NewControllerServer(injector, *token, *robloxRightDrag)
	addr := fmt.Sprintf("%s:%d", *host, *port)
	log.Printf("GAME-JOTA Windows Controller listening on http://%s/ (roblox_right_drag=%v)", addr, *robloxRightDrag)
	if err := http.ListenAndServe(addr, srv); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
