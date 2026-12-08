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

	groqSTTModel         = "whisper-large-v3-turbo"
	groqSTTFallbackModel = "whisper-large-v3"
	groqChatModel        = "openai/gpt-oss-120b"
	deepseekChatModel    = "deepseek-chat"
)

const assistantSystemPrompt = `Você é a Íris, assistente de voz divertida e direta do console GAME-JOTA na TV da sala.
Regras obrigatórias:
1. Fale sempre em português do Brasil, de forma natural, amigável e CURTA (no máximo 1 a 2 frases curtas), pois sua resposta será falada na TV durante o jogo.
2. NUNCA use markdown, asteriscos, listas ou emojis na resposta falada.
3. Quando o usuário pedir uma ação no PC ou controle (abrir Roblox, tela cheia, volume, trocar modo, adaptar/colocar botões do controle como J, L, Q, F, modo luta ou modo poderes, fechar jogo, ver status, desligar/reiniciar PC, pausar assistente), USE a ferramenta correspondente.
4. Para desligar ou reiniciar o PC (system_power), NUNCA passe confirmed=true na primeira vez; pergunte primeiro se o usuário tem certeza e só passe confirmed=true se ele confirmar explicitamente.
5. REGRA DE AJUDA NA ESCRITA: NUNCA preencha nem digite nomes de jogos ou palavras no lugar da criança. Sempre que ela perguntar como se escreve uma palavra, pedir ajuda para escrever ou quiser pesquisar um jogo (ex.: Blox Fruits, Brookhaven, Adopt Me, corrida, futebol), USE a ferramenta show_spelling_card com a palavra correta em CAIXA ALTA para mostrar o card transparente grande na tela, fale a palavra (e soletre se ela pedir) e incentive que ela mesma digite olhando o card. Se pedir para fechar ou tirar a palavra da tela, use hide_spelling_card.
6. Interprete com tolerância a fala infantil, erros de pronúncia e transcrições fonéticas do Whisper: "bloquis fruts" é BLOX FRUITS, "brok reven" é BROOKHAVEN, "adote mi" é ADOPT ME, "dors" é DOORS e "pók" é Poki. Se houver um pedido claro de ajuda, jogo ou escrita, responda normalmente, mesmo sem ouvir seu nome. Para ajudar a escrever, use show_spelling_card com a grafia correta em CAIXA ALTA, sem digitar no lugar da criança.
7. Se a fala for para outra pessoa na sala, uma reação espontânea ao jogo, áudio de TV ou fundo, ou um trecho sem sentido sem pedido para você, chame ignore_speech imediatamente e retorne texto vazio. Se precisar sinalizar o descarte sem a ferramenta, retorne somente [IGNORAR].
8. Se o usuário só quiser conversar com você ou tirar dúvida sobre Roblox ou jogos, responda de forma leve e rápida.`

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

	mu       sync.Mutex
	history  []chatMessage
	ttsCache map[string][]byte

	// Injectable hooks for unit tests
	transcribeFn func(audio []byte, filename string) (string, error)
	llmFn        func(messages []chatMessage) (chatMessage, string, error)
	ttsSynthFn   func(text, voice string) ([]byte, error)
	playMP3Fn    func(mp3 []byte) error
	sapiFn       func(text string) error
}

func NewVoiceAssistant(cfg VoiceConfig, server *ControllerServer) *VoiceAssistant {
	va := &VoiceAssistant{
		cfg:      cfg,
		server:   server,
		client:   &http.Client{Timeout: 25 * time.Second},
		ttsCache: make(map[string][]byte),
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
				"name":        "ignore_speech",
				"description": "Use quando a fala captada for conversa paralela (ex.: criança falando com o pai/mãe, reagindo sozinha ao jogo, áudio de TV/fundo) ou ruído sem pedido real para a Íris. NÃO fala nada na TV.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"reason": map[string]any{"type": "string"},
					},
				},
			},
		},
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
				"name":        "configure_buttons",
				"description": "Adapta os botões dinâmicos do controle do Roblox ao vivo no celular e salva para o jogo atual (ex.: modo luta com J e L, modo poderes Z/X/C/V, modo itens 1-4, ou teclas personalizadas).",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"preset_id": map[string]any{
							"type":        "string",
							"enum":        []string{"default", "fight", "powers", "items"},
							"description": "Preset pronto: default (Padrão Q/F/R/1/2), fight (Luta J/L/K/Q/F), powers (Poderes F/Z/X/C/V), items (Itens Q/1/2/3/4).",
						},
						"top_key": map[string]any{
							"type":        "string",
							"description": "Tecla do botão de cima do diamante (ex.: q, j, z, 1).",
						},
						"left_key": map[string]any{
							"type":        "string",
							"description": "Tecla do botão esquerdo do diamante (ex.: l, x, shift, 2).",
						},
						"right_key": map[string]any{
							"type":        "string",
							"description": "Tecla do botão direito do diamante (ex.: k, c, e, 3).",
						},
						"extra_keys": map[string]any{
							"type":        "array",
							"items":       map[string]any{"type": "string"},
							"description": "Até 4 teclas extras na barrinha dinâmica (ex.: [\"j\", \"l\", \"k\", \"f\"] ou [\"z\", \"x\", \"c\", \"v\"]).",
						},
						"name": map[string]any{
							"type":        "string",
							"description": "Nome curto opcional do conjunto de botões (ex.: Luta, Blox Fruits).",
						},
					},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "show_spelling_card",
				"description": "Mostra um card transparente grande em CAIXA ALTA na TV e no celular com a palavra ou nome do jogo para a criança ler e digitar sozinha (nunca digita no lugar dela).",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"word": map[string]any{
							"type":        "string",
							"description": "Palavra ou nome do jogo em CAIXA ALTA, ex: BLOX FRUITS",
						},
					},
					"required": []string{"word"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "hide_spelling_card",
				"description": "Fecha o card transparente da palavra na TV e no celular.",
				"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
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
				"name":        "pause_assistant",
				"description": "Coloca a assistente Íris em modo espera/silêncio até o usuário chamar por Íris novamente.",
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

func (va *VoiceAssistant) groqTranscribeModel(audio []byte, filename, model string) (string, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(audio); err != nil {
		return "", err
	}
	_ = mw.WriteField("model", model)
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
	req.Header.Set("User-Agent", "GAME-JOTA/1.0")

	resp, err := va.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("groq stt (%s) status %d: %s", model, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", err
	}
	return strings.TrimSpace(parsed.Text), nil
}

func (va *VoiceAssistant) groqTranscribe(audio []byte, filename string) (string, error) {
	if va.cfg.GroqAPIKey == "" {
		return "", fmt.Errorf("GROQ_API_KEY not configured for STT")
	}
	if filename == "" {
		filename = "voice.m4a"
	}
	t0 := time.Now()
	text, err := va.groqTranscribeModel(audio, filename, groqSTTModel)
	if err == nil {
		log.Printf("[VOICE][STT] ok model=%s ms=%d bytes=%d text=%q", groqSTTModel, time.Since(t0).Milliseconds(), len(audio), text)
		return text, nil
	}
	log.Printf("[VOICE][STT] primary failed (%v), trying fallback %s", err, groqSTTFallbackModel)
	t1 := time.Now()
	text2, err2 := va.groqTranscribeModel(audio, filename, groqSTTFallbackModel)
	if err2 == nil {
		log.Printf("[VOICE][STT] fallback ok model=%s ms=%d text=%q", groqSTTFallbackModel, time.Since(t1).Milliseconds(), text2)
		return text2, nil
	}
	log.Printf("[VOICE][STT] fallback failed: %v", err2)
	return "", err2
}

func (va *VoiceAssistant) callOpenAICompat(endpoint, apiKey, model string, messages []chatMessage) (chatMessage, error) {
	reqBody := map[string]any{
		"model":       model,
		"messages":    messages,
		"tools":       voiceToolDefinitions(),
		"tool_choice": "auto",
		"temperature": 0.4,
		"max_tokens":  300,
	}
	if strings.Contains(model, "gpt-oss") {
		reqBody["reasoning_effort"] = "low"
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
	req.Header.Set("User-Agent", "GAME-JOTA/1.0")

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
		t0 := time.Now()
		msg, err := va.callOpenAICompat(groqChatURL, va.cfg.GroqAPIKey, groqChatModel, messages)
		if err == nil && (strings.TrimSpace(msg.Content) != "" || len(msg.ToolCalls) > 0) {
			log.Printf("[VOICE][LLM] ok provider=groq model=%s ms=%d tools=%d", groqChatModel, time.Since(t0).Milliseconds(), len(msg.ToolCalls))
			return msg, "groq", nil
		}
		if err == nil {
			err = fmt.Errorf("groq returned empty content without tool_calls")
		}
		lastErr = err
		log.Printf("[VOICE][LLM] groq failed (%v), trying DeepSeek fallback", err)
	}
	if va.cfg.DeepSeekAPIKey != "" {
		t1 := time.Now()
		msg, err := va.callOpenAICompat(deepseekChatURL, va.cfg.DeepSeekAPIKey, deepseekChatModel, messages)
		if err == nil {
			log.Printf("[VOICE][LLM] fallback ok provider=deepseek model=%s ms=%d tools=%d", deepseekChatModel, time.Since(t1).Milliseconds(), len(msg.ToolCalls))
			return msg, "deepseek", nil
		}
		lastErr = err
		log.Printf("[VOICE][LLM] deepseek fallback failed: %v", err)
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

	case "configure_buttons":
		if va.server.presets == nil {
			return `{"ok":false,"error":"presets indisponiveis"}`, ""
		}
		presetID, _ := args["preset_id"].(string)
		topKey, _ := args["top_key"].(string)
		leftKey, _ := args["left_key"].(string)
		rightKey, _ := args["right_key"].(string)
		name, _ := args["name"].(string)
		var extraKeys []string
		if rawList, ok := args["extra_keys"].([]any); ok {
			for _, item := range rawList {
				if s, ok2 := item.(string); ok2 && strings.TrimSpace(s) != "" {
					extraKeys = append(extraKeys, s)
				}
			}
		}
		preset, ok := va.server.presets.ConfigureCustom(presetID, topKey, leftKey, rightKey, extraKeys, name)
		if !ok {
			return `{"ok":false,"error":"nenhuma tecla valida informada"}`, ""
		}
		va.server.BroadcastJSON(va.server.presets.ActivePayload())
		return fmt.Sprintf(`{"ok":true,"preset":%q,"top":%q,"left":%q,"right":%q}`, preset.Name, preset.TopBtn.Key, preset.LeftBtn.Key, preset.RightBtn.Key), "configure_buttons:" + preset.ID

	case "show_spelling_card":
		word, _ := args["word"].(string)
		word = strings.ToUpper(strings.TrimSpace(word))
		if word == "" {
			return `{"ok":false,"error":"palavra vazia"}`, ""
		}
		ShowSpellingOverlay(word)
		va.server.BroadcastJSON(map[string]any{
			"type":    "spelling_card",
			"visible": true,
			"word":    word,
		})
		return fmt.Sprintf(`{"ok":true,"word":%q}`, word), "show_spelling_card:" + word

	case "hide_spelling_card":
		HideSpellingOverlay()
		va.server.BroadcastJSON(map[string]any{
			"type":    "spelling_card",
			"visible": false,
			"word":    "",
		})
		return `{"ok":true}`, "hide_spelling_card"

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

	case "pause_assistant":
		return `{"ok":true,"mode":"sleep"}`, "voice_sleep"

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
	cacheKey := va.cfg.VoiceName + "|" + text
	va.mu.Lock()
	cached, ok := va.ttsCache[cacheKey]
	va.mu.Unlock()

	var mp3 []byte
	var err error
	if ok && len(cached) > 0 {
		mp3 = cached
	} else {
		mp3, err = va.ttsSynthFn(text, va.cfg.VoiceName)
		if err == nil && len(mp3) > 0 && len(text) <= 90 {
			va.mu.Lock()
			if len(va.ttsCache) < 32 {
				va.ttsCache[cacheKey] = mp3
			}
			va.mu.Unlock()
		}
	}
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

func shouldIgnoreSpeech(msg chatMessage) bool {
	if strings.EqualFold(strings.TrimSpace(msg.Content), "[IGNORAR]") {
		return true
	}
	for _, tc := range msg.ToolCalls {
		if tc.Function.Name == "ignore_speech" {
			return true
		}
	}
	return false
}

func ignoredSpeechResult(transcript string, actions []string) VoiceResult {
	return VoiceResult{Transcript: transcript, Actions: actions, Provider: "ignored", TTS: "muted"}
}

func (va *VoiceAssistant) ProcessText(userText string, speak bool) (VoiceResult, error) {
	userText = strings.TrimSpace(userText)
	if userText == "" {
		return VoiceResult{}, fmt.Errorf("empty transcript")
	}

	va.mu.Lock()
	// Keep short conversational history (last 8 messages)
	history := va.history
	if len(history) > 8 {
		history = history[len(history)-8:]
	}
	ctx := va.server.injector.Foreground()
	sysMsg := chatMessage{
		Role:    "system",
		Content: fmt.Sprintf("%s\nContexto atual da TV: app=%s, janela=%q.", assistantSystemPrompt, ctx.App, ctx.Title),
	}
	msgs := make([]chatMessage, 0, len(history)+2)
	msgs = append(msgs, sysMsg)
	msgs = append(msgs, history...)
	msgs = append(msgs, chatMessage{Role: "user", Content: userText})
	va.mu.Unlock()

	msg, provider, err := va.llmFn(msgs)
	if err != nil {
		return VoiceResult{}, err
	}
	if shouldIgnoreSpeech(msg) {
		return ignoredSpeechResult(userText, []string{"ignore_speech"}), nil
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
			if shouldIgnoreSpeech(finalMsg) {
				return ignoredSpeechResult(userText, []string{"ignore_speech"}), nil
			}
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
	voiceMode := ""
	for _, a := range actions {
		if a == "voice_sleep" {
			voiceMode = "sleep"
		}
	}
	return VoiceResult{
		Transcript: userText,
		Reply:      reply,
		Actions:    actions,
		Provider:   provider,
		TTS:        ttsEngine,
		DurationMs: durMs,
		VoiceMode:  voiceMode,
	}, nil
}

func normalizePT(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	replacer := strings.NewReplacer(
		"á", "a", "à", "a", "â", "a", "ã", "a",
		"é", "e", "ê", "e",
		"í", "i",
		"ó", "o", "ô", "o", "õ", "o",
		"ú", "u",
		"ç", "c",
		",", " ", ".", " ", "!", " ", "?", " ", ";", " ", ":", " ",
		"[", " ", "]", " ", "(", " ", ")", " ", "—", " ", "–", " ",
		"\"", " ", "“", " ", "”", " ", "…", " ",
	)
	s = replacer.Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

func isSleepPhrase(norm string) bool {
	for _, p := range []string{
		"pausa", "pausar", "pode pausar", "para de ouvir", "pare de ouvir",
		"para de escutar", "fica quieta", "fique quieta", "silencio",
		"dorme", "dormir", "descansa", "descansar", "modo espera",
		"espera ai", "tchau iris", "ate logo", "cala a boca", "pode parar",
		"nao precisa ouvir", "chega iris",
	} {
		if strings.Contains(norm, p) {
			return true
		}
	}
	return norm == "chega" || norm == "para" || norm == "tchau"
}

func isStopMicPhrase(norm string) bool {
	for _, p := range []string{
		"desliga o microfone", "desligar microfone", "desativa o microfone",
		"desativar microfone", "desliga a voz", "fechar microfone",
	} {
		if strings.Contains(norm, p) {
			return true
		}
	}
	return false
}

func hasWakeWord(norm string) bool {
	for _, word := range strings.Fields(norm) {
		if word == "iris" || word == "ires" {
			return true
		}
	}
	return false
}

func isParallelOrNoiseSpeech(norm string) bool {
	switch norm {
	case "legendas", "amara", "music", "musica":
		return true
	}
	for _, phrase := range []string{
		"obrigado por assistir", "obrigada por assistir", "inscreva se", "inscreva-se",
		"legendas por", "legendas pela comunidade", "amara org",
	} {
		if strings.Contains(" "+norm+" ", " "+phrase+" ") {
			return true
		}
	}
	for _, address := range []string{
		"pai", "papai", "mae", "mamae", "olha pai", "olha papai", "olha mae", "olha mamae",
		"vem ca pai", "vem ca papai", "vem ca mae", "vem ca mamae",
		"espera pai", "espera papai", "espera mae", "espera mamae",
	} {
		if norm == address || strings.HasPrefix(norm, address+" ") {
			return true
		}
	}

	words := strings.Fields(norm)
	if len(words) == 0 || len(words) > 3 {
		return false
	}
	for _, word := range words {
		switch word {
		case "ai", "ei", "oi", "nossa", "caramba", "morri", "aff", "eita", "opa",
			"calma", "vai", "boa", "ufa", "ah", "eh", "hm":
		default:
			return false
		}
	}
	return true
}

func (va *VoiceAssistant) localReply(transcript, reply, voiceMode string, actions []string, speak bool) VoiceResult {
	ttsEngine, durMs := "muted", 0
	if speak && reply != "" {
		ttsEngine, durMs = va.speakAsync(reply)
	}
	return VoiceResult{
		Transcript: transcript,
		Reply:      reply,
		Actions:    actions,
		Provider:   "local-fast",
		TTS:        ttsEngine,
		DurationMs: durMs,
		VoiceMode:  voiceMode,
	}
}

// tryLocalCommand handles frequent console commands locally without calling the LLM.
func (va *VoiceAssistant) tryLocalCommand(transcript, norm string, speak bool) (VoiceResult, bool) {
	if isStopMicPhrase(norm) {
		return va.localReply(transcript, "Microfone desligado!", "stop", []string{"voice_stop"}, speak), true
	}
	if isSleepPhrase(norm) {
		return va.localReply(transcript, "Beleza, fiquei em espera. É só chamar Íris quando precisar!", "sleep", []string{"voice_sleep"}, speak), true
	}
	// Close spelling card locally (instant, no LLM)
	for _, p := range []string{"fecha o card", "fechar o card", "tira o card", "tirar o card", "tira a palavra", "tirar a palavra", "fecha a palavra", "fechar a palavra", "esconde a palavra", "apaga a palavra"} {
		if strings.Contains(norm, p) {
			HideSpellingOverlay()
			va.server.BroadcastJSON(map[string]any{
				"type":    "spelling_card",
				"visible": false,
				"word":    "",
			})
			return va.localReply(transcript, "Prontinho, tirei a palavra da tela!", "", []string{"hide_spelling_card"}, speak), true
		}
	}
	// Quick greetings (only when short, no extra question)
	for _, g := range []string{"oi iris", "ola iris", "e ai iris", "bom dia iris", "boa tarde iris", "boa noite iris", "acorda iris", "iris"} {
		if norm == g {
			return va.localReply(transcript, "Oi! Tô aqui, o que vamos jogar?", "wake", []string{}, speak), true
		}
	}
	// Compound or long multi-intent sentences go to the LLM for multi-tool calling
	if len(strings.Fields(norm)) > 5 || strings.Contains(" "+norm+" ", " e ") {
		return VoiceResult{}, false
	}
	// Launch Roblox
	for _, p := range []string{"abre o roblox", "abrir o roblox", "abrir roblox", "abre roblox", "inicia o roblox", "iniciar roblox", "jogar roblox"} {
		if strings.Contains(norm, p) {
			if err := va.server.injector.Launch("roblox"); err != nil {
				return va.localReply(transcript, "Não consegui abrir o Roblox agora.", "", []string{}, speak), true
			}
			return va.localReply(transcript, "Abrindo o Roblox!", "", []string{"launch_app:roblox"}, speak), true
		}
	}
	// Launch Poki
	for _, p := range []string{"abre o poki", "abrir o poki", "abrir poki", "abre poki"} {
		if strings.Contains(norm, p) {
			if err := va.server.injector.Launch("browser_poki"); err != nil {
				return va.localReply(transcript, "Não consegui abrir o Poki agora.", "", []string{}, speak), true
			}
			return va.localReply(transcript, "Abrindo o Poki!", "", []string{"launch_app:browser_poki"}, speak), true
		}
	}
	// Fullscreen
	for _, p := range []string{"tela cheia", "fullscreen", "maximiza a tela", "maximizar tela"} {
		if strings.Contains(norm, p) {
			va.server.handlePayload(map[string]any{"type": "fullscreen"})
			return va.localReply(transcript, "Prontinho, tela cheia!", "", []string{"set_fullscreen"}, speak), true
		}
	}
	// Volume controls
	for _, p := range []string{"aumenta o volume", "aumentar volume", "sobe o volume", "mais alto", "aumenta o som"} {
		if strings.Contains(norm, p) {
			for i := 0; i < 4; i++ {
				va.server.tap("VolUp")
			}
			return va.localReply(transcript, "Aumentei o volume!", "", []string{"volume_up"}, speak), true
		}
	}
	for _, p := range []string{"abaixa o volume", "abaixar volume", "diminui o volume", "diminuir volume", "mais baixo", "abaixa o som"} {
		if strings.Contains(norm, p) {
			for i := 0; i < 4; i++ {
				va.server.tap("VolDown")
			}
			return va.localReply(transcript, "Abaixei o volume!", "", []string{"volume_down"}, speak), true
		}
	}
	for _, p := range []string{"deixa mudo", "fica mudo", "tira o som", "tirar o som", "mutar", "muta a tv"} {
		if strings.Contains(norm, p) {
			va.server.tap("VolMute")
			return va.localReply(transcript, "Som alternado!", "", []string{"volume_mute"}, speak), true
		}
	}
	// Control mode switching
	for _, p := range []string{"modo windows", "modo mouse", "navegar no windows"} {
		if strings.Contains(norm, p) {
			va.server.BroadcastJSON(map[string]any{"type": "control_override", "mode": "mouse"})
			return va.localReply(transcript, "Modo Windows ativado!", "", []string{"switch_mode:mouse"}, speak), true
		}
	}
	for _, p := range []string{"modo roblox", "modo controle", "modo jogo"} {
		if strings.Contains(norm, p) {
			va.server.BroadcastJSON(map[string]any{"type": "control_override", "mode": "gamepad", "profile": "wasd"})
			return va.localReply(transcript, "Modo Roblox ativado!", "", []string{"switch_mode:gamepad"}, speak), true
		}
	}
	for _, p := range []string{"modo console", "modo playstation"} {
		if strings.Contains(norm, p) {
			va.server.BroadcastJSON(map[string]any{"type": "control_override", "mode": "gamepad", "profile": "console"})
			return va.localReply(transcript, "Modo Console ativado!", "", []string{"switch_mode:gamepad"}, speak), true
		}
	}
	// Dynamic Roblox button presets (local fast-path, instant)
	if va.server.presets != nil {
		for _, item := range []struct {
			id      string
			reply   string
			phrases []string
		}{
			{"fight", "Ativei os botões de luta com J e L!", []string{"modo luta", "botoes de luta", "coloca j e l", "colocar j e l", "bota j e l"}},
			{"powers", "Ativei os botões de poderes Z, X, C e V!", []string{"modo poderes", "modo poder", "modo blox fruits", "modo bloquis fruts", "botoes de poder"}},
			{"items", "Ativei os botões de itens de 1 a 4!", []string{"modo itens", "botoes de itens", "coloca os numeros"}},
			{"default", "Voltei os botões para o padrão!", []string{"botoes padrao", "controle padrao", "modo padrao"}},
		} {
			for _, p := range item.phrases {
				if strings.Contains(norm, p) {
					va.server.presets.SelectPreset(item.id)
					va.server.BroadcastJSON(va.server.presets.ActivePayload())
					return va.localReply(transcript, item.reply, "", []string{"configure_buttons:" + item.id}, speak), true
				}
			}
		}
	}
	// Close game
	for _, p := range []string{"fecha o jogo", "fechar jogo", "fechar o jogo", "fecha a janela"} {
		if strings.Contains(norm, p) {
			_ = va.server.injector.System("close_app")
			return va.localReply(transcript, "Fechei o jogo!", "", []string{"close_current_app"}, speak), true
		}
	}
	return VoiceResult{}, false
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
	norm := normalizePT(transcript)
	if norm == "" {
		return VoiceResult{
			Transcript: "",
			Reply:      "",
			Actions:    []string{},
			Provider:   "groq-stt",
			TTS:        "none",
		}, nil
	}

	if standby {
		if !hasWakeWord(norm) {
			return VoiceResult{
				Transcript: "",
				Reply:      "",
				Actions:    []string{},
				Provider:   "standby-ignored",
				TTS:        "none",
				VoiceMode:  "sleep",
			}, nil
		}
		if res, ok := va.tryLocalCommand(transcript, norm, speak); ok {
			if res.VoiceMode == "" {
				res.VoiceMode = "wake"
			}
			return res, nil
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

	if !hasWakeWord(norm) && isParallelOrNoiseSpeech(norm) {
		return ignoredSpeechResult(transcript, nil), nil
	}
	if res, ok := va.tryLocalCommand(transcript, norm, speak); ok {
		return res, nil
	}
	return va.ProcessText(transcript, speak)
}
