# GAME-JOTA

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white)](win-controller/)
[![PWA](https://img.shields.io/badge/PWA-iOS%2015%2B%20%7C%20Android-2563eb)](win-controller/pwa/)

**Use seu celular como controle sem fio de baixa latência para jogar no PC — com teclado horizontal ao vivo e a assistente de voz infantil Íris.**

O **GAME-JOTA** é um servidor leve em **Go (zero dependências externas)** que roda direto no seu PC Windows conectado à TV ou monitor e expõe um **controle virtual PWA** no navegador do celular — otimizado inclusive para aparelhos mais antigos como **iPhone 6s (iOS 15)**.

---

## Principais Recursos

- **Binário único em Go (`win-controller/`):** usa apenas a biblioteca padrão do Go + Win32 `SendInput` nativo, baixíssimo consumo de CPU/RAM e latência local de rede (~25 ms).
- **Controle PWA estilo console (iOS 15+ e Android):**
  - Perfis em 1 toque: **Roblox 3D** (`WASD` + câmera 3D + zoom + ataque), **Poki** e **Console** (PlayStation / emuladores).
  - **Touchpad inteligente:** gira a câmera 3D quando o Roblox real está em foco e muda automaticamente para cursor livre (`🖱️ Cur`) no Windows/navegador sem abrir submenus acidentais; 2 toques = clique esquerdo imediato.
  - **Teclado virtual horizontal estilo console (`⌨️`):** digitação em **tempo real, letra por letra**, em CAIXA ALTA, 100% horizontal mesmo com o bloqueio de rotação ativado no celular.
- **Assistente de voz "Íris" (opcional):**
  - Escuta contínua hands-free via Web Audio API (16 kHz PCM WAV + VAD) com orb flutuante arrastável.
  - **Fast-path local** (sem chamar LLM) para comandos frequentes: pausar, acordar (*"Íris"*), abrir Roblox/Poki, tela cheia, volume, trocar modo e fechar jogo + cache MP3 em RAM.
  - Voz neural do Microsoft Edge TTS (`pt-BR-FranciscaNeural`) tocando direto na TV/PC (com fallback offline Windows SAPI).
  - **Modo Pedagógico de Escrita:** quando a criança pergunta *"Íris, como escreve Blox Fruits?"*, a Íris **nunca digita no lugar dela** — abre um **card translúcido gigante em CAIXA ALTA** (centralizado na TV sem roubar foco + sincronizado no celular acima do teclado virtual) para a criança ler e digitar sozinha.

---

## Início Rápido

```bash
# 1. Compilar para Windows (do Windows, Linux ou macOS)
cd win-controller
GOOS=windows GOARCH=amd64 go build -ldflags="-s -w -H=windowsgui" -o game-jota-win.exe .

# 2. (Opcional) Configurar chaves da assistente Íris
cp voice.env.example voice.env
# Edite voice.env com sua GROQ_API_KEY (e opcionalmente DEEPSEEK_API_KEY)

# 3. Executar game-jota-win.exe no PC Windows e abrir no celular na mesma rede Wi-Fi:
#    - Sem voz (HTTP):  http://<IP-DO-PC>:8787/
#    - Com voz (HTTPS): https://<IP-DO-PC>:8788/  (instale o certificado em http://<IP-DO-PC>:8787/ca.crt)
```

> Veja o guia detalhado de instalação, flags, configuração no iPhone e comandos de voz em **[`win-controller/README.md`](win-controller/README.md)**.

---

## Estrutura do Projeto

| Caminho | Descrição |
|---|---|
| [`win-controller/`](win-controller/) | Servidor Go Windows (WebSocket, Win32 `SendInput`, TLS local, overlay pedagógico Win32 e assistente Íris) |
| [`win-controller/pwa/`](win-controller/pwa/) | Interface do controle PWA (ES5 compatível com iOS 15 Safari) + teclado horizontal |
| [`win-controller/tests/`](win-controller/tests/) | Testes unitários do controle PWA em Node (`node --test`) |
| [`win-controller/voice.env.example`](win-controller/voice.env.example) | Template seguro de variáveis de ambiente para a assistente Íris |

---

## Rodando os Testes

```bash
# Backend Go (11 testes)
(cd win-controller && go test -v ./...)

# Frontend PWA em Node sem browser (6 testes)
node --test win-controller/tests/console.test.mjs
```

---

## Segurança por Design

- **Nenhuma credencial, token ou IP privado versionado no repositório.**
- O servidor gera token aleatório (`0600`) e certificado TLS local automaticamente para o IP LAN da máquina.
- Veja [`SECURITY.md`](SECURITY.md) e [`CONTRIBUTING.md`](CONTRIBUTING.md).

## Licença

Distribuído sob a licença **MIT**. Veja [`LICENSE`](LICENSE) para mais detalhes.
