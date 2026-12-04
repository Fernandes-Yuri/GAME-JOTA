# GAME-JOTA

**Cloud gaming hub + orquestrador de GPU efêmera para Fire TV (Vega OS).**

O GAME-JOTA transforma uma Fire TV Stick (Vega OS) em um console em nuvem: a TV fala
apenas com um homelab leve na LAN, que orquestra uma GPU efêmera (por hora, no
Brasil), abre um túnel SSH e expõe um player web em tela cheia. O controle fica no
celular (PWA pareado por QR Code). Toda instância de GPU é **destruída** ao fim da
sessão.

```
Fire TV (Vega OS) ──HTTP :8088 (APIs/QR)──────┐
                  ──HTTPS :8443 (player)──────┤
                                              ├──> Homelab (orquestrador + proxy)
Celular (PWA) ────HTTPS :8787 (pareamento)────┘         │
                                                       ├── SSH tunnel (só loopback)
                                                       v
                                              GPU efêmera (container Selkies
                                              + PPSSPP/PCSX2/RPCS3 + Hub)
                                                       │
                                                       v
                                              Cloudflare R2 (roms/firmware/saves)
```

## Componentes

| Diretório | Papel |
|---|---|
| `orchestrator/` | FastAPI: seleção de oferta, ciclo da sessão (5 etapas), watchdog financeiro, R2 sync, InputBridge e proxy HTTP/WebSocket (`:8088` HTTP e `:8443` TLS) |
| `docker/console/` | Imagem do console (Selkies + Hub + emuladores + configurações de controle), publicada no GHCR |
| `console-hub/` | Hub web exibido na GPU (jogos web e biblioteca sincronizada) |
| `pwa-controller/` | Controle virtual (iPhone 6s/Safari iOS 15): perfis Poki/3D/Console, analógico, botões, hub e touchpad |
| `vega-app/` | App React Native for Vega (`.vpkg` armv7) para a Fire TV |
| `scripts/` | Bootstrap/túnel da GPU, deploy do homelab (systemd), build/instalação na TV e upload seguro para o R2 |
| `.github/workflows/` | Build da imagem do console no GHCR e CI leve (pytest, `node --test`, Jest, `bash -n`, pyflakes) |

## Segurança por design

- **Nenhuma credencial no repositório.** As chaves do R2 e da Vast.ai ficam apenas
  em variáveis de ambiente no homelab (arquivo `0600`, carregado pelo `systemd`).
- **Nenhum IP/host privado versionado.** URL do homelab é injetada em tempo de build
  pelo `scripts/vega/build-vega-app.sh` e os arquivos de build são restaurados ao fim.
- **GPU sempre destruída**: `stop` sincroniza saves no R2 e executa `destroy`; watchdog
  por ociosidade e teto de sessão; nunca se deixa a instância apenas "parada".
- **Sessão em RAM**: perfil/cookies e credenciais de runtime ficam em `tmpfs` dentro da
  GPU; o `rclone.conf` é enviado por stdin do SSH e nunca aparece em logs/`argv`.
- **Nada de portas de streaming abertas na GPU**: o túnel SSH escuta somente em
  loopback (`127.0.0.1`) e o proxy do homelab é a única porta exposta na LAN.

## Desenvolvimento local

```bash
# Testes do orquestrador/hub (Python 3.12+)
python -m pytest orchestrator/tests console-hub/tests -q

# PWA (Node 24+)
node --test pwa-controller/tests

# App da TV (Jest)
(cd vega-app && npx jest --ci)
```

### Build do app da TV (`.vpkg` armv7)

O app usa o **Vega SDK** (não redistribuído neste repositório). Com o SDK instalado e
`vega-app/node_modules` presente:

```bash
KEPLER_SDK_PATH="$HOME/vega/sdk/vega-sdk/main/<versao>" \
VEGA_ORCHESTRATOR_URL="http://<homelab>:8088" \
VEGA_PLAYER_URL="https://<homelab>:8443" \
  ./scripts/vega/build-vega-app.sh

VEGA_SDK_PATH="$HOME/vega/sdk/vega-sdk/main/<versao>" \
FIRE_TV_HOST="<fire-tv>:5555" \
  ./scripts/vega/install-vega-app.sh
```

> `VEGA_PLAYER_URL` **precisa ser HTTPS** (WebCodecs/Selkies exigem Secure Context);
> `VEGA_ORCHESTRATOR_URL` permanece HTTP para o `fetch` do app na LAN.

### Imagem do console

`ghcr.io/fernandes-yuri/game-jota-console:latest` — construída pelo workflow
`Build console image` a partir de `docker/console/` (inclui Selkies em modo
websockets, Hub e configurações de PPSSPP/PCSX2/RPCS3). Nenhum build pesado deve ser
feito em máquina de desenvolvimento; use o GitHub Actions.

## Mapa de controle (PWA Console)

| Botão | Tecla |
|---|---|
| Analógico/D-pad | Up / Down / Left / Right |
| ✕ / ○ / □ / △ | z / x / a / s |
| L1 / R1 | q / e |
| Start / Select | Return / Shift_R |

O mesmo contrato é usado pelos três emuladores (há teste automatizado comparando
`controller.js` com as configurações de PPSSPP, PCSX2 e RPCS3).

## Estado do projeto

- Fases 1–3 implementadas e integradas (console na GPU, orquestrador, R2, proxy
  HTTP/WS, PWA e mapa de controles).
- Fase 4: app da TV e validação de campo em andamento (vídeo/áudio, retorno ao
  standby e validação física em Fire TV/iPhone).
