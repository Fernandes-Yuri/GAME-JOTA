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

export KEPLER_SDK_PATH="$VEGA_SDK_PATH"
export PATH="$VEGA_SDK_PATH/bin:$PATH"

# URL do jota vai embutida no bundle (build-time). O arquivo é restaurado ao
# final para nunca versionar IP da LAN.
CONFIG_FILE="$APP_DIR/src/build-config.ts"
# Backup em arquivo (não em variável de shell: command substitution remove o
# newline final e deixaria o working tree sujo após o build).
CONFIG_BACKUP="$(mktemp)"
cp "$CONFIG_FILE" "$CONFIG_BACKUP"
restore_config() {
  cp "$CONFIG_BACKUP" "$CONFIG_FILE"
  rm -f "$CONFIG_BACKUP"
}
trap restore_config EXIT INT TERM

{
  echo "// Arquivo gerado por scripts/vega/build-vega-app.sh — restaurado ao fim do build."
  echo "// Não editar/comitar com IP da LAN."
  printf "export const BUILD_ORCHESTRATOR_URL: string = '%s';\n" "$VEGA_ORCHESTRATOR_URL"
} >"$CONFIG_FILE"

if [[ -z "$VEGA_ORCHESTRATOR_URL" ]]; then
  echo "AVISO: VEGA_ORCHESTRATOR_URL vazio — o app apontará para http://127.0.0.1:8088 (só dev)." >&2
fi

echo "==> build Vega ($VEGA_BUILD_TYPE) em $APP_DIR"
echo "    KEPLER_SDK_PATH=$KEPLER_SDK_PATH"
echo "    VEGA_ORCHESTRATOR_URL=${VEGA_ORCHESTRATOR_URL:-<vazio>}"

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
