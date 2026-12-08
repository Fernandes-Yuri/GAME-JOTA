package main

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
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
	"net"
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

type wsClient struct {
	conn    net.Conn
	writeMu sync.Mutex
}

func (c *wsClient) sendJSON(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	return writeWSFrame(c.conn, 0x1, raw)
}

type ControllerServer struct {
	injector        InputInjector
	token           string
	robloxRightDrag bool
	startedAt       time.Time
	staticHandler   http.Handler
	indexHTML       []byte
	voice           *VoiceAssistant
	presets         *RobloxPresetStore
	logger          *RingFileLogger
	caCertPEM       []byte

	mu             sync.Mutex
	activeClients  int
	wsClients      map[*wsClient]struct{}
	dragTimer      *time.Timer
	dragGeneration uint64
}

func NewControllerServer(injector InputInjector, token string, robloxRightDrag bool) *ControllerServer {
	sub, err := fs.Sub(embeddedPWA, "pwa")
	if err != nil {
		log.Fatalf("failed to load embedded pwa: %v", err)
	}
	indexHTML, _ := fs.ReadFile(sub, "index.html")
	if iconBytes, err := fs.ReadFile(sub, "apple-touch-icon.png"); err == nil && len(iconBytes) > 0 {
		b64 := base64.StdEncoding.EncodeToString(iconBytes)
		replaced := strings.Replace(
			string(indexHTML),
			`href="/apple-touch-icon.png"`,
			`href="data:image/png;base64,`+b64+`"`,
			1,
		)
		indexHTML = []byte(replaced)
	}
	s := &ControllerServer{
		injector:        injector,
		token:           token,
		robloxRightDrag: robloxRightDrag,
		startedAt:       time.Now(),
		staticHandler:   http.FileServer(http.FS(sub)),
		indexHTML:       indexHTML,
		presets:         NewRobloxPresetStore("", nil),
		wsClients:       make(map[*wsClient]struct{}),
	}
	s.voice = NewVoiceAssistant(VoiceConfig{VoiceName: defaultEdgeVoice, HTTPSPort: 8788}, s)
	return s
}

func (s *ControllerServer) BroadcastJSON(v any) {
	s.mu.Lock()
	clients := make([]*wsClient, 0, len(s.wsClients))
	for c := range s.wsClients {
		clients = append(clients, c)
	}
	s.mu.Unlock()
	for _, c := range clients {
		_ = c.sendJSON(v)
	}
}

func (s *ControllerServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Log only fixed page paths, never pairing tokens or query strings.
	switch r.URL.Path {
	case "/", "/controller", "/index.html", "/diagnostic.html":
		log.Printf("[PWA] page=%s tls=%t client=%s", r.URL.Path, r.TLS != nil, r.RemoteAddr)
	case "/diagnostic-ready":
		log.Printf("[PWA] diagnostic JavaScript executed client=%s", r.RemoteAddr)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if strings.HasSuffix(r.URL.Path, ".png") {
		w.Header().Set("Cache-Control", "public, max-age=86400")
	} else {
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	}
	switch r.URL.Path {
	case "/apple-touch-icon.png", "/apple-touch-icon-precomposed.png":
		r.URL.Path = "/apple-touch-icon.png"
		s.staticHandler.ServeHTTP(w, r)
		return
	case "/ca.crt":
		if len(s.caCertPEM) == 0 {
			http.Error(w, "CA certificate not available", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/x-x509-ca-cert")
		w.Header().Set("Content-Disposition", `attachment; filename="game-jota-ca.crt"`)
		_, _ = w.Write(s.caCertPEM)
		return
	case "/api/logs":
		if !s.authorizeRequest(r) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(formatLogTail(s.logger, 120)))
		return
	case "/api/voice", "/api/voice/text", "/api/voice/status":
		s.handleVoiceAPI(w, r)
		return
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
			"ips":     activeLANIPStrings(),
		})
		return
	case "/", "/index.html", "/controller":
		if r.URL.Query().Get("token") == "" && s.token != "" {
			http.Redirect(w, r, "/?token="+url.QueryEscape(s.token), http.StatusFound)
			return
		}
		if len(s.indexHTML) > 0 {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(s.indexHTML)
			return
		}
		if r.URL.Path == "/controller" {
			r.URL.Path = "/"
		}
	}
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
	case "close_spelling_card":
		HideSpellingOverlay()
		s.BroadcastJSON(map[string]any{
			"type":    "spelling_card",
			"visible": false,
			"word":    "",
		})
	case "set_button_preset":
		if s.presets != nil {
			presetID, _ := payload["preset_id"].(string)
			if presetID == "cycle" || presetID == "" {
				s.presets.CyclePreset()
				s.BroadcastJSON(s.presets.ActivePayload())
			} else if _, ok := s.presets.SelectPreset(presetID); ok {
				s.BroadcastJSON(s.presets.ActivePayload())
			}
		}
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

	client := &wsClient{conn: conn}
	s.mu.Lock()
	s.activeClients++
	s.wsClients[client] = struct{}{}
	active := s.activeClients
	s.mu.Unlock()
	log.Printf("Controller connected from %s (active=%d)", r.RemoteAddr, active)

	defer func() {
		s.mu.Lock()
		s.dragGeneration++
		delete(s.wsClients, client)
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

	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		var previous AppContext
		first := true
		placeTick := 0
		for {
			ctx := s.injector.Foreground()
			if first || ctx != previous {
				wasFirst := first
				first = false
				previous = ctx
				if err := client.sendJSON(ctx); err != nil {
					conn.Close()
					return
				}
				if wasFirst && s.presets != nil {
					if err := client.sendJSON(s.presets.ActivePayload()); err != nil {
						conn.Close()
						return
					}
				}
			}
			placeTick++
			if s.presets != nil && ctx.App == "roblox" && placeTick%6 == 0 {
				if _, _, changed := s.presets.SyncDetectedPlace(); changed {
					s.BroadcastJSON(s.presets.ActivePayload())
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
			client.writeMu.Lock()
			conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
			err := writeWSFrame(conn, 0xA, data)
			client.writeMu.Unlock()
			if err != nil {
				return
			}
		case 0x1: // Text
			var payload map[string]any
			if err := json.Unmarshal(data, &payload); err != nil {
				continue
			}
			if reply := s.handlePayload(payload); reply != nil {
				if err := client.sendJSON(reply); err != nil {
					return
				}
			}
		}
	}
}

func (s *ControllerServer) authorizeRequest(r *http.Request) bool {
	if s.token == "" {
		return true
	}
	if r.Header.Get("Authorization") == "Bearer "+s.token {
		return true
	}
	if r.URL.Query().Get("token") == s.token {
		return true
	}
	return false
}

func (s *ControllerServer) handleVoiceAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if !s.authorizeRequest(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if s.voice == nil {
		http.Error(w, "Voice assistant unavailable", http.StatusServiceUnavailable)
		return
	}

	switch r.URL.Path {
	case "/api/voice/status":
		if r.Method != "GET" {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		_ = json.NewEncoder(w).Encode(s.voice.StatusPayload())
		return

	case "/api/voice/text":
		if r.Method != "POST" {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			Text  string `json:"text"`
			Speak *bool  `json:"speak"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		if err := dec.Decode(&body); err != nil || strings.TrimSpace(body.Text) == "" {
			http.Error(w, "Invalid JSON or empty text", http.StatusBadRequest)
			return
		}
		speak := true
		if body.Speak != nil {
			speak = *body.Speak
		}
		res, err := s.voice.ProcessText(body.Text, speak)
		if err != nil {
			log.Printf("[VOICE][API] /api/voice/text error: %v", err)
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(res)
		return

	case "/api/voice":
		if r.Method != "POST" {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		audio, err := io.ReadAll(io.LimitReader(r.Body, 10<<20))
		if err != nil || len(audio) == 0 {
			http.Error(w, "Empty audio payload", http.StatusBadRequest)
			return
		}
		ct := strings.ToLower(r.Header.Get("Content-Type"))
		filename := "voice.m4a"
		switch {
		case strings.Contains(ct, "webm"):
			filename = "voice.webm"
		case strings.Contains(ct, "wav"):
			filename = "voice.wav"
		case strings.Contains(ct, "ogg"):
			filename = "voice.ogg"
		}
		speak := r.URL.Query().Get("mute") != "1"
		standby := r.URL.Query().Get("standby") == "1"
		res, err := s.voice.ProcessAudioWithMode(audio, filename, speak, standby)
		if err != nil {
			log.Printf("[VOICE][API] /api/voice error (bytes=%d standby=%v): %v", len(audio), standby, err)
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(res)
		return
	}
}

func main() {
	exePath, _ := os.Executable()
	exeDir := filepath.Dir(exePath)

	appLogger := initAppLogger(filepath.Join(exeDir, "game-jota.log"))
	defer appLogger.Close()

	host := flag.String("host", "0.0.0.0", "Listen host")
	port := flag.Int("port", 8787, "HTTP listen port")
	httpsPort := flag.Int("https-port", 8788, "HTTPS listen port for iOS mic Push-to-Talk (0 to disable)")
	certDir := flag.String("cert-dir", filepath.Join(exeDir, "certs"), "Directory for local TLS CA/server certs")
	tlsIP := flag.String("tls-ip", "", "Optional extra LAN IP for local TLS certificate SAN (auto-detected when empty)")
	voiceEnv := flag.String("voice-env", filepath.Join(exeDir, "voice.env"), "Path to voice.env with GROQ_API_KEY / DEEPSEEK_API_KEY")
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
	srv.logger = appLogger
	if cfgRoot, err := os.UserConfigDir(); err == nil {
		srv.presets = NewRobloxPresetStore(filepath.Join(cfgRoot, "game-jota", "roblox-presets.json"), nil)
	}
	voiceCfg := loadVoiceConfig(*voiceEnv, *httpsPort)
	srv.voice = NewVoiceAssistant(voiceCfg, srv)

	if *httpsPort > 0 {
		var extraIPs []string
		if ip := strings.TrimSpace(*tlsIP); ip != "" {
			extraIPs = append(extraIPs, ip)
		}
		bundle, err := ensureLocalTLS(*certDir, extraIPs...)
		if err != nil {
			log.Printf("Local TLS setup failed (HTTPS disabled): %v", err)
		} else {
			srv.caCertPEM = bundle.CACertPEM
			httpsAddr := fmt.Sprintf("%s:%d", *host, *httpsPort)
			httpsServer := &http.Server{
				Addr:    httpsAddr,
				Handler: srv,
				TLSConfig: &tls.Config{
					GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
						log.Printf("[TLS-DIAG] client_hello peer=%s versions=%v alpn=%q", hello.Conn.RemoteAddr(), hello.SupportedVersions, hello.SupportedProtos)
						return nil, nil
					},
					GetCertificate: bundle.GetCertificate,
				},
			}
			go func() {
				log.Printf("GAME-JOTA HTTPS listening on https://%s/ (CA at /ca.crt, active_ips=%v)", httpsAddr, activeLANIPStrings())
				if err := httpsServer.ListenAndServeTLS("", ""); err != nil {
					log.Printf("HTTPS server error: %v", err)
				}
			}()
		}
	}

	addr := fmt.Sprintf("%s:%d", *host, *port)
	log.Printf("GAME-JOTA Windows Controller listening on http://%s/ (roblox_right_drag=%v, voice=%v)", addr, *robloxRightDrag, srv.voice.Enabled())
	if err := http.ListenAndServe(addr, srv); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
