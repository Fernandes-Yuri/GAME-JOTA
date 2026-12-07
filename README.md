# GAME-JOTA

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white)](win-controller/)
[![PWA](https://img.shields.io/badge/PWA-iOS%2015%2B%20%7C%20Android-2563eb)](win-controller/pwa/)

**Transforme o PC da sala (ou uma GPU em nuvem na Fire TV) em um console completo controlado pelo celular, com teclado horizontal ao vivo e a assistente de voz infantil Íris.**

O projeto reúne duas arquiteturas complementares no mesmo repositório:

1. **[`win-controller/`](win-controller/README.md) — Windows Direct Controller + Assistente Íris *(ativo / pronto para uso na sala)***
   Um único executável Go (zero dependências externas) que roda direto em qualquer PC Windows conectado à TV, expondo um controle PWA otimizado para iPhone/Android, teclado virtual horizontal letra por letra e a assistente de voz **Íris** com modo pedagógico de escrita.
2. **Cloud Gaming Hub para Fire TV (Vega OS)** (`orchestrator/`, `docker/console/`, `console-hub/`, `pwa-controller/`, `vega-app/`)
   Orquestrador de GPU efêmera na nuvem com streaming Selkies, emuladores (PPSSPP/PCSX2/RPCS3), sincronização de saves em Cloudflare R2 e controle PWA pareado por QR Code.

---

## Destaques do Controle + Assistente Íris (`win-controller/`)

- **Controle PWA estilo console** (compatível até com **iPhone 6s / iOS 15**):
  - Perfis em 1 toque: **Roblox 3D**, **Poki** e **Console** (PlayStation/emuladores).
  - **Touchpad inteligente:** gira câmera 3D apenas dentro do Roblox real e muda automaticamente para cursor livre no Windows/navegador sem abrir submenus acidentais; 2 toques = clique esquerdo imediato.
  - **Teclado virtual horizontal estilo console (`⌨️`):** digitação em **tempo real, letra por letra**, em CAIXA ALTA, 100% horizontal mesmo com bloqueio de rotação no celular.
- **Assistente de voz Íris (hands-free):**
  - Captura contínua via Web Audio API + VAD, transcrição Groq Whisper, LLM Groq Llama 3.3 70B (com fallback DeepSeek) e voz neural Microsoft Edge TTS (`pt-BR-FranciscaNeural`) tocando direto na TV HDMI.
  - Fast-path local sem LLM para comandos frequentes + cache MP3 em RAM.
  - **Modo Pedagógico de Escrita:** quando a criança pergunta *"Íris, como escreve Blox Fruits?"*, a Íris **nunca digita no lugar dela** — exibe um **card translúcido gigante em CAIXA ALTA** (centralizado na TV sem roubar foco + sincronizado no celular acima do teclado) para a criança ler e digitar sozinha.

> Veja o guia completo de compilação, HTTPS no iPhone e configuração da Íris em **[`win-controller/README.md`](win-controller/README.md)**.

---

## Estrutura do Repositório

| Diretório | Papel |
|---|---|
| [`win-controller/`](win-controller/) | Servidor Windows direto em Go (zero deps), PWA Console v2, teclado horizontal, overlay Win32 pedagógico e assistente de voz Íris |
| `orchestrator/` | FastAPI (arquitetura Cloud/Fire TV): ciclo de sessão de GPU efêmera, watchdog financeiro, R2 sync, InputBridge e proxy HTTP/WS |
| `docker/console/` | Imagem do console em nuvem (Selkies + Hub + PPSSPP/PCSX2/RPCS3) |
| `console-hub/` | Hub web de jogos exibido na GPU |
| `pwa-controller/` | Controle virtual original (preserva o contrato dos testes de `orchestrator/`) |
| `vega-app/` | App React Native for Vega (`.vpkg` armv7) para Fire TV |
| `scripts/` | Scripts de bootstrap, deploy e automação |

---

## Início Rápido (`win-controller/`)

```bash
# 1. Compilar para Windows (do Windows, Linux ou macOS)
cd win-controller
GOOS=windows GOARCH=amd64 go build -ldflags="-s -w -H=windowsgui" -o game-jota-win.exe .

# 2. (Opcional) Configurar chaves da assistente Íris
cp voice.env.example voice.env
# Edite voice.env com sua GROQ_API_KEY

# 3. Executar no Windows e abrir no celular:
# http://<IP-DO-PC>:8787/  (ou https://<IP-DO-PC>:8788/ para microfone no iOS)
```

---

## Rodando os Testes

```bash
# Windows Direct Controller (Go) + PWA (Node)
(cd win-controller && go test -v ./...)
node --test win-controller/tests/console.test.mjs

# Orquestrador / Hub / PWA legado (Python + Node)
python -m pytest orchestrator/tests console-hub/tests -q
node --test pwa-controller/tests
```

---

## Segurança por Design

- **Nenhuma credencial, token ou IP privado versionado no repositório.**
- O `win-controller` gera token aleatório (`0600`) e certificado TLS local automaticamente para o IP LAN da máquina.
- Veja [`SECURITY.md`](SECURITY.md) e [`CONTRIBUTING.md`](CONTRIBUTING.md) para boas práticas e como contribuir.

## Licença

Distribuído sob a licença **MIT**. Veja [`LICENSE`](LICENSE) para mais detalhes.
