# GAME-JOTA — Windows Direct Controller + Assistente Íris

Transforme qualquer PC Windows conectado à TV da sala em um **console controlado pelo celular (PWA)** — otimizado inclusive para aparelhos antigos como **iPhone 6s (iOS 15)** — com **zero dependências externas em Go**, **teclado horizontal ao vivo** e a assistente de voz infantil **Íris**.

## Destaques

- **Binário único em Go (`win-controller/`):** usa apenas biblioteca padrão do Go + Win32 `SendInput` nativo, consumo mínimo de RAM/CPU e prioridade alta.
- **Controle PWA otimizado para paisagem (ES5 / iOS 15+):**
  - Perfis em 1 toque: **Roblox 3D** (`WASD` + câmera 3D + zoom + ataque), **Poki** e **Console** (PlayStation/emuladores).
  - **Touchpad inteligente:** gira câmera 3D automaticamente quando o Roblox real está em foco e muda para cursor livre (`🖱️ Cur`) no Windows/navegador sem abrir submenus acidentais; 2 toques = clique esquerdo imediato.
  - **Teclado virtual horizontal estilo console (`⌨️`):** digitação em **tempo real letra por letra** em CAIXA ALTA, mantendo a orientação horizontal mesmo em celulares com rotação travada.
- **Assistente de voz "Íris" (opcional):**
  - Escuta contínua hands-free via Web Audio API (16 kHz PCM WAV + VAD) com orb flutuante arrastável.
  - Fast-path local sem LLM para comandos frequentes (pausar, acordar, abrir Roblox/Poki, tela cheia, volume, trocar modo, fechar jogo) + cache MP3 em RAM.
  - Voz neural do Microsoft Edge TTS (`pt-BR-FranciscaNeural`) reproduzida direto na TV HDMI (com fallback offline Windows SAPI).
  - **Modo Pedagógico de Escrita:** quando a criança pergunta *"Íris, como escreve Blox Fruits?"*, a Íris **não digita no lugar dela** — abre um **card translúcido gigante em CAIXA ALTA** (centralizado na TV sem roubar foco + sincronizado no celular acima do teclado virtual) para a própria criança ler e digitar sozinha.

---

## Requisitos

- **PC na TV:** Windows 10 ou 11 (64-bit).
- **Compilação:** Go 1.22+ (pode compilar direto no Windows ou fazer cross-compile a partir do Linux/macOS).
- **Celular:** iOS 15+ (Safari) ou Android (Chrome) na mesma rede Wi-Fi (LAN).
- **Para ativar a Íris (opcional):** chave de API gratuita/paga do [Groq](https://console.groq.com/) (Whisper + Llama 3.3 70B) e opcionalmente [DeepSeek](https://platform.deepseek.com/) como fallback.

---

## Compilação rápida

### No Windows (PowerShell)

```powershell
cd win-controller
go build -ldflags="-s -w -H=windowsgui" -o game-jota-win.exe .
```

### Cross-compile no Linux / macOS

```bash
cd win-controller
GOOS=windows GOARCH=amd64 go build -ldflags="-s -w -H=windowsgui" -o game-jota-win.exe .
```

> Remova `-H=windowsgui` se quiser ver os logs em uma janela de terminal durante testes.

---

## Como rodar no Windows

1. Copie `game-jota-win.exe` para uma pasta no PC da TV (ex.: `C:\game-jota\`).
2. *(Opcional — Assistente Íris)* Copie [`voice.env.example`](voice.env.example) para `C:\game-jota\voice.env` e preencha `GROQ_API_KEY`.
3. Execute `game-jota-win.exe` (ou crie uma tarefa no Agendador de Tarefas do Windows no logon do usuário interativo para iniciar automaticamente com a TV).

### Flags disponíveis

| Flag | Padrão | Descrição |
|---|---|---|
| `-host` | `0.0.0.0` | Interface de escuta |
| `-port` | `8787` | Porta HTTP (controle + download da CA em `/ca.crt`) |
| `-https-port` | `8788` | Porta HTTPS para microfone no iOS (`0` desativa) |
| `-cert-dir` | `<dir-exe>/certs` | Pasta dos certificados TLS locais gerados automaticamente |
| `-tls-ip` | *(auto)* | IP LAN extra opcional para o SAN do certificado TLS |
| `-voice-env` | `<dir-exe>/voice.env` | Caminho do arquivo de chaves da assistente Íris |
| `-token` | *(aleatório)* | Token de pareamento (gerado e salvo em `%APPDATA%\game-jota\controller-token` se omitido) |
| `-roblox-right-drag` | `true` | Segura botão direito ao arrastar câmera quando o Roblox está em foco |

---

## Configurando no iPhone (PWA + Microfone da Íris)

1. Descubra o IP local do PC Windows (`ipconfig`, ex.: `192.168.1.50`).
2. **Sem voz (HTTP simples):** abra `http://<IP-DO-PC>:8787/` no Safari e adicione à Tela de Início.
3. **Com voz / Assistente Íris (HTTPS exigido pelo iOS):**
   - Abra `http://<IP-DO-PC>:8787/ca.crt` no Safari e instale o perfil **GAME-JOTA Local CA**.
   - Vá em **Ajustes → Geral → Sobre → Certificados Confiáveis** e ative a confiança para **GAME-JOTA Local CA**.
   - *(Opcional, evita pedir permissão toda vez)* Vá em **Ajustes → Safari → Microfone → Permitir**.
   - Acesse `https://<IP-DO-PC>:8788/` no Safari → **Compartilhar → Adicionar à Tela de Início**.

---

## Comandos de voz da Íris

- **Pausar (modo espera):** *"pausa"*, *"fica quieta"*, *"para de ouvir"*, *"silêncio"*, *"dorme"*, *"tchau Íris"*
- **Acordar em standby:** dizer **"Íris"** (ex.: *"Íris, abre o Roblox"*)
- **Desligar microfone:** *"desliga o microfone"* / *"desativa o microfone"*
- **Ações rápidas locais (instantâneas, sem LLM):** abrir Roblox, abrir Poki, tela cheia, aumentar/abaixar/mutar volume, modo Windows/Roblox/Console, fechar jogo, tirar a palavra da tela (*"tira a palavra"* / *"fecha o card"*).
- **Ajuda na escrita:** *"Íris, como escreve Blox Fruits?"*, *"Íris, como escreve corrida?"* → abre o card transparente em CAIXA ALTA na TV e no celular.

---

## Testes automatizados

```bash
# Backend Go (11 testes: WebSocket, contexto, drag, TLS, voz, fast-path, cache TTS, card pedagógico)
cd win-controller && go test -v ./...

# Frontend PWA em Node sem browser (6 testes)
node --test win-controller/tests/console.test.mjs
```
