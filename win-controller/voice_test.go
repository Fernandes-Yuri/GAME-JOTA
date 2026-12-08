package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestGenerateSecMSGECAndLocalTLS(t *testing.T) {
	gec := generateSecMSGEC(time.Unix(1733550000, 0).UTC())
	// v2 format: "<16 hex>-<64 hex>" = 81 chars
	if len(gec) != 81 || gec[16] != '-' || gec != strings.ToUpper(gec) {
		t.Fatalf("unexpected Sec-MS-GEC v2: %q (len=%d)", gec, len(gec))
	}

	dir := t.TempDir()
	bundle, err := ensureLocalTLS(dir, "192.0.2.10")
	if err != nil {
		t.Fatalf("ensureLocalTLS failed: %v", err)
	}
	if !bytes.Contains(bundle.CACertPEM, []byte("BEGIN CERTIFICATE")) {
		t.Fatalf("invalid CA PEM")
	}

	// Second call must reuse existing CA
	bundle2, err := ensureLocalTLS(dir, "192.0.2.10")
	if err != nil {
		t.Fatalf("ensureLocalTLS reuse failed: %v", err)
	}
	if !bytes.Equal(bundle.CACertPEM, bundle2.CACertPEM) {
		t.Fatalf("expected CA cert to be reused across restarts")
	}

	// Third call with a new Ethernet/repeater IP must keep the exact same CA while expanding server.crt to cover BOTH IPs
	bundle3, err := ensureLocalTLS(dir, "192.0.2.20")
	if err != nil {
		t.Fatalf("ensureLocalTLS expansion failed: %v", err)
	}
	if !bytes.Equal(bundle.CACertPEM, bundle3.CACertPEM) {
		t.Fatalf("expected CA cert to remain identical when adding repeater IP")
	}
	srvPEM, err := os.ReadFile(bundle3.ServerCertPath)
	if err != nil {
		t.Fatal(err)
	}
	leaf := parseLeafCert(srvPEM)
	if leaf == nil {
		t.Fatal("failed to parse expanded leaf cert")
	}
	seen := map[string]bool{}
	for _, ip := range leaf.IPAddresses {
		seen[ip.String()] = true
	}
	if !seen["192.0.2.10"] || !seen["192.0.2.20"] {
		t.Fatalf("expected both Wi-Fi and repeater IPs in server.crt, got %v", leaf.IPAddresses)
	}
}

func TestVoiceAssistantToolCallingAndEndpoints(t *testing.T) {
	mock := NewInputInjector().(*MockInputInjector)
	srv := NewControllerServer(mock, "secret-token", true)
	srv.caCertPEM = []byte("-----BEGIN CERTIFICATE-----\nTEST\n-----END CERTIFICATE-----\n")

	va := NewVoiceAssistant(VoiceConfig{
		GroqAPIKey: "fake-groq",
		VoiceName:  "pt-BR-FranciscaNeural",
		HTTPSPort:  8788,
	}, srv)

	va.transcribeFn = func(audio []byte, filename string) (string, error) {
		if len(audio) == 0 {
			return "", errors.New("empty")
		}
		return "abre o roblox e aumenta o volume", nil
	}

	callCount := 0
	va.llmFn = func(messages []chatMessage) (chatMessage, string, error) {
		callCount++
		if callCount == 1 {
			tc1 := toolCall{ID: "tc1", Type: "function"}
			tc1.Function.Name = "launch_app"
			tc1.Function.Arguments = `{"app_id":"roblox"}`
			tc2 := toolCall{ID: "tc2", Type: "function"}
			tc2.Function.Name = "set_volume"
			tc2.Function.Arguments = `{"action":"up","steps":2}`
			return chatMessage{Role: "assistant", ToolCalls: []toolCall{tc1, tc2}}, "groq", nil
		}
		return chatMessage{Role: "assistant", Content: "Prontinho, abri o Roblox e subi o volume!"}, "groq", nil
	}

	spokenCh := make(chan int, 1)
	va.ttsSynthFn = func(text, voice string) ([]byte, error) {
		if voice != "pt-BR-FranciscaNeural" {
			t.Errorf("expected pt-BR-FranciscaNeural, got %s", voice)
		}
		return []byte("FAKE_MP3_BYTES"), nil
	}
	va.playMP3Fn = func(mp3 []byte) error {
		spokenCh <- len(mp3)
		return nil
	}
	srv.voice = va

	// 1) GET /ca.crt works without token
	req := httptest.NewRequest("GET", "/ca.crt", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "BEGIN CERTIFICATE") {
		t.Fatalf("unexpected /ca.crt response: %d", rec.Code)
	}

	// 2) GET /api/voice/status requires token
	req = httptest.NewRequest("GET", "/api/voice/status", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	req = httptest.NewRequest("GET", "/api/voice/status", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pt-BR-FranciscaNeural") {
		t.Fatalf("unexpected /api/voice/status: %d %s", rec.Code, rec.Body.String())
	}

	// 3) POST /api/voice runs STT -> LLM tool calling -> Edge TTS playback
	req = httptest.NewRequest("POST", "/api/voice", bytes.NewReader([]byte("FAKE_M4A_AUDIO")))
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("Content-Type", "audio/mp4")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/voice failed: %d %s", rec.Code, rec.Body.String())
	}
	var res VoiceResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if res.Transcript != "abre o roblox e aumenta o volume" || res.TTS != "edge" || len(res.Actions) != 2 {
		t.Fatalf("unexpected voice result: %#v", res)
	}
	select {
	case n := <-spokenCh:
		if n != len("FAKE_MP3_BYTES") {
			t.Fatalf("unexpected mp3 len %d", n)
		}
	case <-time.After(time.Second):
		t.Fatalf("expected playMP3Fn to be called asynchronously")
	}
}

func TestVoicePowerRequiresConfirmationAndSAPIFallback(t *testing.T) {
	mock := NewInputInjector().(*MockInputInjector)
	srv := NewControllerServer(mock, "tok", true)
	va := NewVoiceAssistant(VoiceConfig{DeepSeekAPIKey: "fake-ds", VoiceName: "pt-BR-FranciscaNeural"}, srv)

	tc := toolCall{ID: "p1", Type: "function"}
	tc.Function.Name = "system_power"
	tc.Function.Arguments = `{"action":"shutdown","confirmed":false}`

	out, label := va.executeTool(tc)
	if label != "power_needs_confirm" || !strings.Contains(out, "needs_confirmation") {
		t.Fatalf("expected shutdown without confirmed=true to require confirmation, got %s %s", label, out)
	}

	sapiCalled := make(chan string, 1)
	va.ttsSynthFn = func(text, voice string) ([]byte, error) {
		return nil, errors.New("offline")
	}
	va.sapiFn = func(text string) error {
		sapiCalled <- text
		return nil
	}
	engine, _ := va.speakAsync("Teste offline")
	if engine != "sapi" {
		t.Fatalf("expected sapi fallback, got %s", engine)
	}
	select {
	case txt := <-sapiCalled:
		if txt != "Teste offline" {
			t.Fatalf("unexpected sapi text: %q", txt)
		}
	case <-time.After(time.Second):
		t.Fatalf("expected sapiFn to be called")
	}
}

func TestLocalFastPathAndTTSCache(t *testing.T) {
	mock := NewInputInjector().(*MockInputInjector)
	srv := NewControllerServer(mock, "tok", true)
	va := NewVoiceAssistant(VoiceConfig{GroqAPIKey: "fake", VoiceName: "pt-BR-FranciscaNeural"}, srv)

	// LLM must NOT be called for local fast-path commands
	va.llmFn = func(messages []chatMessage) (chatMessage, string, error) {
		t.Fatalf("LLM should not be called on local fast-path")
		return chatMessage{}, "", nil
	}
	ttsCalls := 0
	va.ttsSynthFn = func(text, voice string) ([]byte, error) {
		ttsCalls++
		return []byte("MP3_DATA_CACHED"), nil
	}
	va.playMP3Fn = func(mp3 []byte) error { return nil }

	// 1) Sleep command with accents/punctuation
	va.transcribeFn = func(audio []byte, filename string) (string, error) {
		return "Íris, para de ouvir!", nil
	}
	res, err := va.ProcessAudioWithMode([]byte("wav"), "v.wav", true, false)
	if err != nil || res.Provider != "local-fast" || res.VoiceMode != "sleep" {
		t.Fatalf("expected local sleep fast-path, got %#v err=%v", res, err)
	}

	// 2) Standby ignores speech without "Íris"
	va.transcribeFn = func(audio []byte, filename string) (string, error) {
		return "olha esse gol no jogo", nil
	}
	res, err = va.ProcessAudioWithMode([]byte("wav"), "v.wav", true, true)
	if err != nil || res.Provider != "standby-ignored" || res.VoiceMode != "sleep" {
		t.Fatalf("expected standby ignore, got %#v err=%v", res, err)
	}

	// 3) Standby wakes on "Íris, abre o Roblox!" and uses fast-path without LLM
	va.transcribeFn = func(audio []byte, filename string) (string, error) {
		return "Íris, abre o Roblox!", nil
	}
	res, err = va.ProcessAudioWithMode([]byte("wav"), "v.wav", true, true)
	if err != nil || res.Provider != "local-fast" || res.VoiceMode != "wake" {
		t.Fatalf("expected wake + local launch, got %#v err=%v", res, err)
	}

	// 4) Second identical reply hits TTS RAM cache (no extra Edge TTS call)
	before := ttsCalls
	_, _ = va.ProcessAudioWithMode([]byte("wav"), "v.wav", true, true)
	if ttsCalls != before {
		t.Fatalf("expected TTS cache hit, calls went from %d to %d", before, ttsCalls)
	}
}

func TestSpellingCardAndNoAutoType(t *testing.T) {
	mock := NewInputInjector().(*MockInputInjector)
	srv := NewControllerServer(mock, "tok", true)
	va := NewVoiceAssistant(VoiceConfig{GroqAPIKey: "fake", VoiceName: "pt-BR-FranciscaNeural"}, srv)
	va.ttsSynthFn = func(text, voice string) ([]byte, error) { return []byte("MP3"), nil }
	va.playMP3Fn = func(mp3 []byte) error { return nil }

	// Verify type_text is NOT exposed to the LLM (child types it themselves)
	for _, tool := range voiceToolDefinitions() {
		fn := tool["function"].(map[string]any)
		if fn["name"] == "type_text" {
			t.Fatalf("type_text should not be exposed to LLM")
		}
	}

	call := 0
	va.llmFn = func(messages []chatMessage) (chatMessage, string, error) {
		call++
		if call == 1 {
			tc := toolCall{ID: "tc-spell", Type: "function"}
			tc.Function.Name = "show_spelling_card"
			tc.Function.Arguments = `{"word":"Blox Fruits"}`
			return chatMessage{Role: "assistant", ToolCalls: []toolCall{tc}}, "groq", nil
		}
		return chatMessage{Role: "assistant", Content: "Coloquei BLOX FRUITS na tela para você digitar!"}, "groq", nil
	}

	res, err := va.ProcessText("como escreve blox fruits", true)
	if err != nil {
		t.Fatalf("ProcessText failed: %v", err)
	}
	if getStubSpellingOverlayWord() != "BLOX FRUITS" {
		t.Fatalf("expected TV overlay word BLOX FRUITS, got %q", getStubSpellingOverlayWord())
	}
	if len(mock.Events) != 0 {
		t.Fatalf("expected zero typed keys on PC, got %v", mock.Events)
	}
	if len(res.Actions) != 1 || res.Actions[0] != "show_spelling_card:BLOX FRUITS" {
		t.Fatalf("unexpected actions: %v", res.Actions)
	}

	// Local fast-path closes card without calling LLM
	va.llmFn = func(messages []chatMessage) (chatMessage, string, error) {
		t.Fatalf("LLM should not be called when closing card")
		return chatMessage{}, "", nil
	}
	va.transcribeFn = func(audio []byte, filename string) (string, error) {
		return "tira a palavra", nil
	}
	closeRes, err := va.ProcessAudioWithMode([]byte("wav"), "v.wav", true, false)
	if err != nil || closeRes.Provider != "local-fast" {
		t.Fatalf("expected local-fast close, got %#v err=%v", closeRes, err)
	}
	if getStubSpellingOverlayWord() != "" {
		t.Fatalf("expected TV overlay hidden, got %q", getStubSpellingOverlayWord())
	}

	// WebSocket close_spelling_card also hides overlay
	ShowSpellingOverlay("BROOKHAVEN")
	srv.handlePayload(map[string]any{"type": "close_spelling_card"})
	if getStubSpellingOverlayWord() != "" {
		t.Fatalf("expected close_spelling_card to hide overlay, got %q", getStubSpellingOverlayWord())
	}
}

func TestVoiceIgnoresParallelSpeechLocally(t *testing.T) {
	for _, transcript := range []string{
		"pai, olha esse bicho aqui",
		"Papai, abre o Roblox",
		"Espera, mãe!",
		"Vem cá, pai!",
		"Morri!",
		"Vai, vai!",
		"Obrigado por assistir!",
		"Inscreva-se no canal",
		"Legendas pela comunidade Amara.org",
		"[Música]",
		"(Music)",
	} {
		t.Run(transcript, func(t *testing.T) {
			mock := NewInputInjector().(*MockInputInjector)
			va := NewVoiceAssistant(VoiceConfig{}, NewControllerServer(mock, "tok", true))
			va.transcribeFn = func([]byte, string) (string, error) { return transcript, nil }
			va.llmFn = func([]chatMessage) (chatMessage, string, error) {
				t.Fatal("LLM called for locally ignored speech")
				return chatMessage{}, "", nil
			}
			va.ttsSynthFn = func(string, string) ([]byte, error) {
				t.Fatal("TTS called for locally ignored speech")
				return nil, nil
			}

			res, err := va.ProcessAudioWithMode([]byte("wav"), "v.wav", true, false)
			want := VoiceResult{Transcript: transcript, Provider: "ignored", TTS: "muted"}
			if err != nil || !reflect.DeepEqual(res, want) {
				t.Fatalf("got %#v, err=%v, want %#v", res, err, want)
			}
			if len(va.history) != 0 || len(mock.Events) != 0 {
				t.Fatalf("discard changed history or sent input: %v, %v", va.history, mock.Events)
			}
		})
	}
}

func TestVoiceIgnoresSpeechClassifiedByLLM(t *testing.T) {
	ignore := toolCall{ID: "ignore", Type: "function"}
	ignore.Function.Name = "ignore_speech"
	launch := toolCall{ID: "launch", Type: "function"}
	launch.Function.Name = "launch_app"
	launch.Function.Arguments = `{"app_id":"roblox"}`
	for name, response := range map[string]chatMessage{
		"tool":   {Role: "assistant", ToolCalls: []toolCall{launch, ignore}},
		"marker": {Role: "assistant", Content: " [IGNORAR] "},
	} {
		t.Run(name, func(t *testing.T) {
			mock := NewInputInjector().(*MockInputInjector)
			va := NewVoiceAssistant(VoiceConfig{}, NewControllerServer(mock, "tok", true))
			for i := 0; i < 5; i++ {
				va.history = append(va.history, chatMessage{Role: "user", Content: "Oi, Íris"}, chatMessage{Role: "assistant", Content: "Oi!"})
			}
			wantHistory := append([]chatMessage(nil), va.history...)
			calls := 0
			va.llmFn = func([]chatMessage) (chatMessage, string, error) {
				calls++
				return response, "groq", nil
			}
			va.ttsSynthFn = func(string, string) ([]byte, error) {
				t.Fatal("TTS called for ignored speech")
				return nil, nil
			}

			const transcript = "Você viu como ficou aquele castelo?"
			res, err := va.ProcessText(transcript, true)
			want := VoiceResult{Transcript: transcript, Actions: []string{"ignore_speech"}, Provider: "ignored", TTS: "muted"}
			if err != nil || !reflect.DeepEqual(res, want) {
				t.Fatalf("got %#v, err=%v, want %#v", res, err, want)
			}
			if calls != 1 || !reflect.DeepEqual(va.history, wantHistory) || len(mock.Events) != 0 {
				t.Fatalf("expected one LLM call, unchanged history and no input, got %d calls, %v, %v", calls, va.history, mock.Events)
			}
		})
	}
}

func TestVoiceSpellingWithChildSpeechAndWakeWord(t *testing.T) {
	for _, tc := range []struct {
		transcript string
		word       string
	}{
		{"Íris, como escreve brok reven?", "BROOKHAVEN"},
		{"Íris, mostra pro meu pai como escreve Roblox", "ROBLOX"},
		{"Pai, Íres, como escreve Roblox?", "ROBLOX"},
	} {
		t.Run(tc.transcript, func(t *testing.T) {
			mock := NewInputInjector().(*MockInputInjector)
			va := NewVoiceAssistant(VoiceConfig{}, NewControllerServer(mock, "tok", true))
			t.Cleanup(HideSpellingOverlay)
			va.transcribeFn = func([]byte, string) (string, error) { return tc.transcript, nil }
			va.llmFn = func(messages []chatMessage) (chatMessage, string, error) {
				if messages[len(messages)-1].Role == "tool" {
					return chatMessage{Role: "assistant", Content: "Olha a palavra na tela!"}, "groq", nil
				}
				if messages[len(messages)-1].Content != tc.transcript ||
					!strings.Contains(messages[0].Content, `"brok reven" é BROOKHAVEN`) {
					t.Fatalf("missing original transcript or phonetic guidance: %v", messages)
				}
				spell := toolCall{ID: "spell", Type: "function"}
				spell.Function.Name = "show_spelling_card"
				spell.Function.Arguments = `{"word":"` + strings.ToLower(tc.word) + `"}`
				return chatMessage{Role: "assistant", ToolCalls: []toolCall{spell}}, "groq", nil
			}

			res, err := va.ProcessAudioWithMode([]byte("wav"), "v.wav", false, false)
			if err != nil || res.Provider != "groq" || !reflect.DeepEqual(res.Actions, []string{"show_spelling_card:" + tc.word}) {
				t.Fatalf("unexpected spelling response: %#v, err=%v", res, err)
			}
			if word := getStubSpellingOverlayWord(); word != tc.word || len(mock.Events) != 0 {
				t.Fatalf("expected overlay %q without typing, got %q and %v", tc.word, word, mock.Events)
			}
		})
	}
}
