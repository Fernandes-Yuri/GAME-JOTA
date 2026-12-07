package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	groqSTTURL      = "https://api.groq.com/openai/v1/audio/transcriptions"
	groqChatURL     = "https://api.groq.com/openai/v1/chat/completions"
	deepseekChatURL = "https://api.deepseek.com/chat/completions"

	groqSTTModel      = "whisper-large-v3-turbo"
	groqChatModel     = "llama-3.3-70b-versatile"
	deepseekChatModel = "deepseek-chat"
)

const assistantSystemPrompt = `Você é a Francisca, assistente de voz divertida e direta do console GAME-JOTA na TV da sala.
Regras obrigatórias:
1. Fale sempre em português do Brasil, de forma natural, amigável e CURTA (no máximo 1 a 2 frases curtas), pois sua resposta será falada na TV durante o jogo.
2. NUNCA use markdown, asteriscos, listas ou emojis na resposta falada.
3. Quando o usuário pedir uma ação no PC ou controle (abrir Roblox, tela cheia, volume, trocar modo, digitar texto, fechar jogo, ver status, desligar/reiniciar PC), USE a ferramenta correspondente.
4. Para desligar ou reiniciar o PC (system_power), NUNCA passe confirmed=true na primeira vez; pergunte primeiro se o usuário tem certeza e só passe confirmed=true se ele confirmar explicitamente.
5. Se o usuário só quiser conversar ou tirar dúvida sobre Roblox ou jogos, responda de forma leve e rápida.`

type VoiceConfig struct {
	GroqAPIKey     string
	DeepSeekAPIKey string
	VoiceName      string
	HTTPSPort      int
}

func loadVoiceConfig(envPath string, httpsPort int) VoiceConfig {
	cfg := VoiceConfig{
		GroqAPIKey:     strings.TrimSpace(os.Getenv("GROQ_API_KEY")),
		DeepSeekAPIKey: strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY")),
		VoiceName:      strings.TrimSpace(os.Getenv("VOICE_NAME")),
		HTTPSPort:      httpsPort,
	}
	if envPath != "" {
		if raw, err := os.ReadFile(envPath); err == nil {
			for _, line := range strings.Split(string(raw), "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				k, v, ok := strings.Cut(line, "=")
				if !ok {
					continue
				}
				k = strings.TrimSpace(k)
				v = strings.Trim(strings.TrimSpace(v), `"'`)
				switch k {
				case "GROQ_API_KEY":
					if cfg.GroqAPIKey == "" {
						cfg.GroqAPIKey = v
					}
				case "DEEPSEEK_API_KEY":
					if cfg.DeepSeekAPIKey == "" {
						cfg.DeepSeekAPIKey = v
					}
				case "VOICE_NAME":
					if cfg.VoiceName == "" {
						cfg.VoiceName = v
					}
				}
			}
		}
	}
	if cfg.VoiceName == "" {
		cfg.VoiceName = defaultEdgeVoice
	}
	return cfg
}

type chatMessage struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type chatCompletionResp struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
}

type VoiceResult struct {
	Transcript string   `json:"transcript"`
	Reply      string   `json:"reply"`
	Actions    []string `json:"actions"`
	Provider   string   `json:"provider"`
	TTS        string   `json:"tts"`
	DurationMs int      `json:"duration_ms"`
	VoiceMode  string   `json:"voice_mode,omitempty"`
}

type VoiceAssistant struct {
	cfg    VoiceConfig
	server *ControllerServer
	client *http.Client

	mu      sync.Mutex
	history []chatMessage

	// Injectable hooks for unit tests
	transcribeFn func(audio []byte, filename string) (string, error)
	llmFn        func(messages []chatMessage) (chatMessage, string, error)
	ttsSynthFn   func(text, voice string) ([]byte, error)
	playMP3Fn    func(mp3 []byte) error
	sapiFn       func(text string) error
}

func NewVoiceAssistant(cfg VoiceConfig, server *ControllerServer) *VoiceAssistant {
	va := &VoiceAssistant{
		cfg:    cfg,
		server: server,
		client: &http.Client{Timeout: 25 * time.Second},
	}
	va.transcribeFn = va.groqTranscribe
	va.llmFn = va.callLLMWithFallback
	va.ttsSynthFn = SynthesizeEdgeTTS
	va.playMP3Fn = playMP3OnTV
	va.sapiFn = speakOfflineSAPI
	return va
}

func (va *VoiceAssistant) Enabled() bool {
	return va.cfg.GroqAPIKey != "" || va.cfg.DeepSeekAPIKey != ""
}

func (va *VoiceAssistant) StatusPayload() map[string]any {
	providers := []string{}
	if va.cfg.GroqAPIKey != "" {
		providers = append(providers, "groq")
	}
	if va.cfg.DeepSeekAPIKey != "" {
		providers = append(providers, "deepseek")
	}
	return map[string]any{
		"enabled":    va.Enabled(),
		"stt":        va.cfg.GroqAPIKey != "",
		"voice":      va.cfg.VoiceName,
		"providers":  providers,
		"https_port": va.cfg.HTTPSPort,
	}
}

func voiceToolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"type": "function",
			"function": map[string]any{
				"name":        "launch_app",
				"description": "Abre um jogo ou aplicativo no PC da TV.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"app_id": map[string]any{
							"type": "string",
							"enum": []string{"roblox", "browser_poki"},
						},
					},
					"required": []string{"app_id"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "set_fullscreen",
				"description": "Alterna tela cheia no jogo ou navegador aberto na TV.",
				"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "set_volume",
				"description": "Aumenta, diminui ou silencia o volume do PC/TV.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"action": map[string]any{"type": "string", "enum": []string{"up", "down", "mute"}},
						"steps":  map[string]any{"type": "integer", "minimum": 1, "maximum": 10},
					},
					"required": []string{"action"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "switch_mode",
				"description": "Troca o modo ou perfil do controle no celular.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"mode":    map[string]any{"type": "string", "enum": []string{"gamepad", "mouse", "games"}},
						"profile": map[string]any{"type": "string", "enum": []string{"wasd", "poki", "console"}},
					},
					"required": []string{"mode"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "type_text",
				"description": "Digita um texto na janela ativa do PC (chat do Roblox, pesquisa, etc).",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"text": map[string]any{"type": "string"},
					},
					"required": []string{"text"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "close_current_app",
				"description": "Fecha a janela do jogo ou aplicativo atual no PC.",
				"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "get_pc_status",
				"description": "Consulta qual janela/jogo está aberto agora no PC da TV.",
				"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "system_power",
				"description": "Desliga ou reinicia o PC da TV. Só passe confirmed=true se o usuário já tiver confirmado explicitamente.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"action":    map[string]any{"type": "string", "enum": []string{"shutdown", "reboot"}},
						"confirmed": map[string]any{"type": "boolean"},
					},
					"required": []string{"action", "confirmed"},
				},
			},
		},
	}
}

func (va *VoiceAssistant) groqTranscribe(audio []byte, filename string) (string, error) {
	if va.cfg.GroqAPIKey == "" {
		return "", fmt.Errorf("GROQ_API_KEY not configured for STT")
	}
	if filename == "" {
		filename = "voice.m4a"
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(audio); err != nil {
		return "", err
	}
	_ = mw.WriteField("model", groqSTTModel)
	_ = mw.WriteField("language", "pt")
	_ = mw.WriteField("response_format", "json")
	if err := mw.Close(); err != nil {
		return "", err
	}

	req, err := http.NewRequest("POST", groqSTTURL, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+va.cfg.GroqAPIKey)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("User-Agent", "Mozilla/5.0")

	resp, err := va.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("groq stt status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", err
	}
	return strings.TrimSpace(parsed.Text), nil
}

func (va *VoiceAssistant) callOpenAICompat(endpoint, apiKey, model string, messages []chatMessage) (chatMessage, error) {
	reqBody := map[string]any{
		"model":       model,
		"messages":    messages,
		"tools":       voiceToolDefinitions(),
		"tool_choice": "auto",
		"temperature": 0.4,
		"max_tokens":  180,
	}
	rawReq, err := json.Marshal(reqBody)
	if err != nil {
		return chatMessage{}, err
	}
	req, err := http.NewRequest("POST", endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return chatMessage{}, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0")

	resp, err := va.client.Do(req)
	if err != nil {
		return chatMessage{}, err
	}
	defer resp.Body.Close()
	rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return chatMessage{}, fmt.Errorf("llm status %d: %s", resp.StatusCode, strings.TrimSpace(string(rawResp)))
	}
	var parsed chatCompletionResp
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return chatMessage{}, err
	}
	if len(parsed.Choices) == 0 {
		return chatMessage{}, fmt.Errorf("llm returned empty choices")
	}
	return parsed.Choices[0].Message, nil
}

func (va *VoiceAssistant) callLLMWithFallback(messages []chatMessage) (chatMessage, string, error) {
	var lastErr error
	if va.cfg.GroqAPIKey != "" {
		msg, err := va.callOpenAICompat(groqChatURL, va.cfg.GroqAPIKey, groqChatModel, messages)
		if err == nil {
			return msg, "groq", nil
		}
		lastErr = err
		log.Printf("Voice Groq LLM failed, trying DeepSeek fallback: %v", err)
	}
	if va.cfg.DeepSeekAPIKey != "" {
		msg, err := va.callOpenAICompat(deepseekChatURL, va.cfg.DeepSeekAPIKey, deepseekChatModel, messages)
		if err == nil {
			return msg, "deepseek", nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no LLM API key configured")
	}
	return chatMessage{}, "", lastErr
}

func (va *VoiceAssistant) executeTool(tc toolCall) (string, string) {
	var args map[string]any
	_ = json.Unmarshal([]byte(tc.Function.Arguments), &args)
	if args == nil {
		args = map[string]any{}
	}
	name := tc.Function.Name

	switch name {
	case "launch_app":
		appID, _ := args["app_id"].(string)
		if appID != "roblox" && appID != "browser_poki" {
			return `{"ok":false,"error":"app desconhecido"}`, ""
		}
		if err := va.server.injector.Launch(appID); err != nil {
			return fmt.Sprintf(`{"ok":false,"error":%q}`, err.Error()), ""
		}
		return fmt.Sprintf(`{"ok":true,"launched":%q}`, appID), "launch_app:" + appID

	case "set_fullscreen":
		va.server.handlePayload(map[string]any{"type": "fullscreen"})
		return `{"ok":true}`, "set_fullscreen"

	case "set_volume":
		action, _ := args["action"].(string)
		steps := 3
		if f, ok := args["steps"].(float64); ok && f >= 1 && f <= 10 {
			steps = int(f)
		}
		switch action {
		case "up":
			for i := 0; i < steps; i++ {
				va.server.tap("VolUp")
			}
			return fmt.Sprintf(`{"ok":true,"volume":"up","steps":%d}`, steps), "volume_up"
		case "down":
			for i := 0; i < steps; i++ {
				va.server.tap("VolDown")
			}
			return fmt.Sprintf(`{"ok":true,"volume":"down","steps":%d}`, steps), "volume_down"
		case "mute":
			va.server.tap("VolMute")
			return `{"ok":true,"volume":"mute"}`, "volume_mute"
		}
		return `{"ok":false,"error":"acao invalida"}`, ""

	case "switch_mode":
		mode, _ := args["mode"].(string)
		profile, _ := args["profile"].(string)
		if mode != "gamepad" && mode != "mouse" && mode != "games" {
			return `{"ok":false,"error":"modo invalido"}`, ""
		}
		va.server.BroadcastJSON(map[string]any{
			"type":    "control_override",
			"mode":    mode,
			"profile": profile,
		})
		return fmt.Sprintf(`{"ok":true,"mode":%q,"profile":%q}`, mode, profile), "switch_mode:" + mode

	case "type_text":
		text, _ := args["text"].(string)
		n := va.server.injector.SendText(text)
		return fmt.Sprintf(`{"ok":true,"typed_chars":%d}`, n), "type_text"

	case "close_current_app":
		if err := va.server.injector.System("close_app"); err != nil {
			return fmt.Sprintf(`{"ok":false,"error":%q}`, err.Error()), ""
		}
		return `{"ok":true}`, "close_current_app"

	case "get_pc_status":
		ctx := va.server.injector.Foreground()
		b, _ := json.Marshal(map[string]any{
			"app":   ctx.App,
			"title": ctx.Title,
		})
		return string(b), "get_pc_status"

	case "system_power":
		action, _ := args["action"].(string)
		confirmed, _ := args["confirmed"].(bool)
		if action != "shutdown" && action != "reboot" {
			return `{"ok":false,"error":"acao invalida"}`, ""
		}
		if !confirmed {
			return `{"ok":false,"needs_confirmation":true,"message":"Peça confirmação explícita ao usuário antes de desligar ou reiniciar."}`, "power_needs_confirm"
		}
		if err := va.server.injector.System(action); err != nil {
			return fmt.Sprintf(`{"ok":false,"error":%q}`, err.Error()), ""
		}
		return fmt.Sprintf(`{"ok":true,"action":%q}`, action), "system_power:" + action
	}

	return `{"ok":false,"error":"ferramenta desconhecida"}`, ""
}

func (va *VoiceAssistant) speakAsync(text string) (string, int) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "none", 0
	}
	mp3, err := va.ttsSynthFn(text, va.cfg.VoiceName)
	if err == nil && len(mp3) > 0 {
		// Edge TTS output is 48 kbps CBR (~6000 bytes/sec)
		durMs := (len(mp3) * 1000) / 6000
		if durMs < 900 {
			durMs = 900
		}
		if durMs > 15000 {
			durMs = 15000
		}
		go func(data []byte) {
			if playErr := va.playMP3Fn(data); playErr != nil {
				log.Printf("TV MP3 playback failed, using SAPI fallback: %v", playErr)
				_ = va.sapiFn(text)
			}
		}(mp3)
		return "edge", durMs
	}
	log.Printf("Edge TTS failed (%v), using Windows SAPI fallback", err)
	go func(t string) {
		_ = va.sapiFn(t)
	}(text)
	// Rough estimate for SAPI (~75ms per char)
	durMs := len(text) * 75
	if durMs < 1200 {
		durMs = 1200
	}
	if durMs > 12000 {
		durMs = 12000
	}
	return "sapi", durMs
}

func (va *VoiceAssistant) ProcessText(userText string, speak bool) (VoiceResult, error) {
	userText = strings.TrimSpace(userText)
	if userText == "" {
		return VoiceResult{}, fmt.Errorf("empty transcript")
	}

	va.mu.Lock()
	// Keep short conversational history (last 8 messages)
	if len(va.history) > 8 {
		va.history = va.history[len(va.history)-8:]
	}
	ctx := va.server.injector.Foreground()
	sysMsg := chatMessage{
		Role:    "system",
		Content: fmt.Sprintf("%s\nContexto atual da TV: app=%s, janela=%q.", assistantSystemPrompt, ctx.App, ctx.Title),
	}
	msgs := make([]chatMessage, 0, len(va.history)+2)
	msgs = append(msgs, sysMsg)
	msgs = append(msgs, va.history...)
	msgs = append(msgs, chatMessage{Role: "user", Content: userText})
	va.mu.Unlock()

	msg, provider, err := va.llmFn(msgs)
	if err != nil {
		return VoiceResult{}, err
	}

	actions := []string{}
	if len(msg.ToolCalls) > 0 {
		msgs = append(msgs, msg)
		for _, tc := range msg.ToolCalls {
			toolOut, actLabel := va.executeTool(tc)
			if actLabel != "" {
				actions = append(actions, actLabel)
			}
			msgs = append(msgs, chatMessage{
				Role:       "tool",
				ToolCallID: tc.ID,
				Name:       tc.Function.Name,
				Content:    toolOut,
			})
		}
		finalMsg, finalProvider, err2 := va.llmFn(msgs)
		if err2 == nil {
			msg = finalMsg
			provider = finalProvider
		}
	}

	reply := strings.TrimSpace(msg.Content)
	if reply == "" {
		if len(actions) > 0 {
			reply = "Prontinho!"
		} else {
			reply = "Não entendi bem, pode repetir?"
		}
	}
	reply = strings.ReplaceAll(reply, "*", "")

	va.mu.Lock()
	va.history = append(va.history,
		chatMessage{Role: "user", Content: userText},
		chatMessage{Role: "assistant", Content: reply},
	)
	if len(va.history) > 8 {
		va.history = va.history[len(va.history)-8:]
	}
	va.mu.Unlock()

	ttsEngine := "muted"
	durMs := 0
	if speak {
		ttsEngine, durMs = va.speakAsync(reply)
	}
	return VoiceResult{
		Transcript: userText,
		Reply:      reply,
		Actions:    actions,
		Provider:   provider,
		TTS:        ttsEngine,
		DurationMs: durMs,
	}, nil
}

func isSleepPhrase(lower string) bool {
	for _, p := range []string{
		"pausa", "pausar", "pode pausar", "fica quieta", "fique quieta",
		"silêncio", "silencio", "dorme", "dormir", "modo espera", "espera aí", "espera ai",
	} {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

func isStopMicPhrase(lower string) bool {
	for _, p := range []string{
		"desliga o microfone", "desligar microfone", "desativa o microfone", "desativar microfone", "desliga a voz",
	} {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

func hasWakeWord(lower string) bool {
	for _, w := range []string{"francisca", "chica", "francis"} {
		if strings.Contains(lower, w) {
			return true
		}
	}
	return false
}

func (va *VoiceAssistant) ProcessAudio(audio []byte, filename string, speak bool) (VoiceResult, error) {
	return va.ProcessAudioWithMode(audio, filename, speak, false)
}

func (va *VoiceAssistant) ProcessAudioWithMode(audio []byte, filename string, speak bool, standby bool) (VoiceResult, error) {
	if len(audio) == 0 {
		return VoiceResult{}, fmt.Errorf("empty audio")
	}
	transcript, err := va.transcribeFn(audio, filename)
	if err != nil {
		return VoiceResult{}, err
	}
	lower := strings.ToLower(strings.TrimSpace(transcript))
	if lower == "" {
		return VoiceResult{
			Transcript: "",
			Reply:      "",
			Actions:    []string{},
			Provider:   "groq-stt",
			TTS:        "none",
		}, nil
	}

	if standby {
		if !hasWakeWord(lower) {
			return VoiceResult{
				Transcript: "",
				Reply:      "",
				Actions:    []string{},
				Provider:   "standby-ignored",
				TTS:        "none",
				VoiceMode:  "sleep",
			}, nil
		}
		res, err := va.ProcessText(transcript, speak)
		if err != nil {
			return res, err
		}
		if res.VoiceMode == "" {
			res.VoiceMode = "wake"
		}
		return res, nil
	}

	if isStopMicPhrase(lower) {
		reply := "Microfone desligado!"
		ttsEngine, durMs := "muted", 0
		if speak {
			ttsEngine, durMs = va.speakAsync(reply)
		}
		return VoiceResult{
			Transcript: transcript,
			Reply:      reply,
			Actions:    []string{"voice_stop"},
			Provider:   "local-voice-cmd",
			TTS:        ttsEngine,
			DurationMs: durMs,
			VoiceMode:  "stop",
		}, nil
	}

	if isSleepPhrase(lower) {
		reply := "Beleza, fiquei em espera. É só chamar Francisca quando precisar!"
		ttsEngine, durMs := "muted", 0
		if speak {
			ttsEngine, durMs = va.speakAsync(reply)
		}
		return VoiceResult{
			Transcript: transcript,
			Reply:      reply,
			Actions:    []string{"voice_sleep"},
			Provider:   "local-voice-cmd",
			TTS:        ttsEngine,
			DurationMs: durMs,
			VoiceMode:  "sleep",
		}, nil
	}

	return va.ProcessText(transcript, speak)
}
