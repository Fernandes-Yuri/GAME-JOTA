#!/usr/bin/env bash
# GAME-JOTA — build do app da TV (Vega OS, .vpkg armv7).
#
# Uso:
#   VEGA_SDK_PATH="$HOME/vega/sdk/vega-sdk/main/2.0.15159" \
#   VEGA_ORCHESTRATOR_URL="http://<ip-do-homelab>:8088" \
#   scripts/vega/build-vega-app.sh
#
# Variáveis (todas opcionais, exceto o SDK se não estiver no caminho padrão):
#   VEGA_SDK_PATH          raiz do Vega SDK (default: $HOME/vega/sdk/vega-sdk/main/2.0.15159)
#   VEGA_BUILD_TYPE        Release (default) | Debug
#   VEGA_ORCHESTRATOR_URL  URL do proxy HTTP do jota, ex. http://<host-lan>:8088
#                          (injetada em src/build-config.ts só durante o build;
#                           sem ela o app usa o default local 127.0.0.1)
#   VEGA_APP_DIR           diretório do app (default: <repo>/vega-app)
#
# Saída: vega-app/build/armv7-release/<app>_armv7.vpkg
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

APP_DIR="${VEGA_APP_DIR:-$REPO_ROOT/vega-app}"
VEGA_SDK_PATH="${VEGA_SDK_PATH:-$HOME/vega/sdk/vega-sdk/main/2.0.15159}"
VEGA_BUILD_TYPE="${VEGA_BUILD_TYPE:-Release}"
VEGA_ORCHESTRATOR_URL="${VEGA_ORCHESTRATOR_URL:-}"
VEGA_PLAYER_URL="${VEGA_PLAYER_URL:-}"
VEGA_PLAYER_TLS_PORT="${VEGA_PLAYER_TLS_PORT:-8443}"

if [[ ! -d "$VEGA_SDK_PATH" ]]; then
  echo "ERRO: VEGA_SDK_PATH não encontrado: $VEGA_SDK_PATH" >&2
  exit 1
fi
if [[ ! -d "$APP_DIR" ]]; then
  echo "ERRO: VEGA_APP_DIR não encontrado: $APP_DIR" >&2
  exit 1
fi
if [[ ! -d "$APP_DIR/node_modules" ]]; then
  echo "ERRO: $APP_DIR/node_modules ausente — rode 'npm ci' (ou copie a base do Music-Baby)." >&2
  exit 1
fi
if [[ -n "$VEGA_ORCHESTRATOR_URL" && ! "$VEGA_ORCHESTRATOR_URL" =~ ^https?:// ]]; then
  echo "ERRO: VEGA_ORCHESTRATOR_URL deve começar com http:// ou https://" >&2
  exit 1
fi
# Normaliza: sem barra final (o app já usa /api/status, /api/qr.png, /).
VEGA_ORCHESTRATOR_URL="${VEGA_ORCHESTRATOR_URL%/}"

# O Selkies/WebCodecs exige Secure Context: o PLAYER usa HTTPS self-signed no
# jota (:8443 por padrão), separado do HTTP :8088 das APIs/QR. Deriva do host
# do orquestrador quando VEGA_PLAYER_URL não é passado explicitamente.
if [[ -z "$VEGA_PLAYER_URL" && -n "$VEGA_ORCHESTRATOR_URL" ]]; then
  _host="${VEGA_ORCHESTRATOR_URL#http://}"
  _host="${_host#https://}"
  _host="${_host%%:*}"
  _host="${_host%%/*}"
  VEGA_PLAYER_URL="https://${_host}:${VEGA_PLAYER_TLS_PORT}"
fi
if [[ -n "$VEGA_PLAYER_URL" && ! "$VEGA_PLAYER_URL" =~ ^https?:// ]]; then
  echo "ERRO: VEGA_PLAYER_URL deve começar com http:// ou https://" >&2
  exit 1
fi
VEGA_PLAYER_URL="${VEGA_PLAYER_URL%/}"

export KEPLER_SDK_PATH="$VEGA_SDK_PATH"
export PATH="$VEGA_SDK_PATH/bin:$PATH"

# URL do jota vai embutida no bundle (build-time). O arquivo é restaurado ao
# final para nunca versionar IP da LAN.
CONFIG_FILE="$APP_DIR/src/build-config.ts"
MANIFEST_FILE="$APP_DIR/manifest.toml"
# Backups em arquivo (não em variável de shell: command substitution remove o
# newline final e deixaria o working tree sujo após o build).
CONFIG_BACKUP="$(mktemp)"
MANIFEST_BACKUP="$(mktemp)"
cp "$CONFIG_FILE" "$CONFIG_BACKUP"
cp "$MANIFEST_FILE" "$MANIFEST_BACKUP"
restore_build_files() {
  cp "$CONFIG_BACKUP" "$CONFIG_FILE"
  cp "$MANIFEST_BACKUP" "$MANIFEST_FILE"
  rm -f "$CONFIG_BACKUP" "$MANIFEST_BACKUP"
}
trap restore_build_files EXIT INT TERM

# O WebView do Vega bloqueia HTTP claro (net::ERR_CLEARTEXT_NOT_PERMITTED) por
# padrão. O proxy do jota fala HTTP na LAN, então o MANIFEST declara a exceção
# apenas para o host do proxy. O host é injetado no build (IP/host da LAN NUNCA
# é versionado): VEGA_CLEARTEXT_HOST ou derivado de VEGA_ORCHESTRATOR_URL.
CLEARTEXT_HOST="${VEGA_CLEARTEXT_HOST:-}"
if [[ -z "$CLEARTEXT_HOST" && -n "$VEGA_ORCHESTRATOR_URL" ]]; then
  CLEARTEXT_HOST="$(printf '%s' "$VEGA_ORCHESTRATOR_URL" | sed -E 's#^[a-z]+://##; s#[:/].*$##')"
fi
if [[ -n "$CLEARTEXT_HOST" ]]; then
  if [[ ! "$CLEARTEXT_HOST" =~ ^[A-Za-z0-9._-]+$ ]]; then
    echo "ERRO: host de cleartext inválido: $CLEARTEXT_HOST" >&2
    exit 1
  fi
  cat >> "$MANIFEST_FILE" <<EOF

[network-traffic-policy]
[network-traffic-policy.cleartext]
allowed-domains = ["$CLEARTEXT_HOST"]
EOF
  echo "    cleartext HTTP liberado no manifest para: $CLEARTEXT_HOST"
fi

{
  echo "// Arquivo gerado por scripts/vega/build-vega-app.sh — restaurado ao fim do build."
  echo "// Não editar/comitar com IP da LAN."
  printf "export const BUILD_ORCHESTRATOR_URL: string = '%s';\n" "$VEGA_ORCHESTRATOR_URL"
  printf "export const BUILD_PLAYER_URL: string = '%s';\n" "$VEGA_PLAYER_URL"
} >"$CONFIG_FILE"

if [[ -z "$VEGA_ORCHESTRATOR_URL" ]]; then
  echo "AVISO: VEGA_ORCHESTRATOR_URL vazio — o app apontará para http://127.0.0.1:8088 (só dev)." >&2
echo "AVISO: VEGA_PLAYER_URL vazio — o player usará ${VEGA_ORCHESTRATOR_URL}/ (HTTP, Selkies pode recusar)." >&2
fi

echo "==> build Vega ($VEGA_BUILD_TYPE) em $APP_DIR"
echo "    KEPLER_SDK_PATH=$KEPLER_SDK_PATH"
echo "    VEGA_ORCHESTRATOR_URL=${VEGA_ORCHESTRATOR_URL:-<vazio>}"
echo "    VEGA_PLAYER_URL=${VEGA_PLAYER_URL:-<vazio>}"

cd "$APP_DIR"
npx react-native build-vega --build-type "$VEGA_BUILD_TYPE"

VPKG=""
for candidate in "$APP_DIR"/build/armv7-release/*.vpkg; do
  if [[ -f "$candidate" ]]; then
    VPKG="$candidate"
  fi
done

if [[ -n "$VPKG" ]]; then
  echo "==> vpkg armv7: $VPKG"
  ls -lh "$VPKG"
else
  echo "ERRO: nenhum .vpkg em $APP_DIR/build/armv7-release/" >&2
  exit 1
fi
