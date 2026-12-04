#!/usr/bin/env bash
# GAME-JOTA — instala e abre o app da TV (Fire TV Stick / Vega OS) via VDA.
#
# Uso:
#   FIRE_TV_HOST="<ip-da-tv>:5555" scripts/vega/install-vega-app.sh
#
# Variáveis (sem IP pessoal hardcoded — sempre via env):
#   FIRE_TV_HOST   ip:porta do VDA na TV (ex. <host-tv>:5555). Se vazio, usa
#                  o device já conectado (VEGA_SERIAL ou o único visível).
#   VEGA_SERIAL    serial do device (alternativa ao FIRE_TV_HOST)
#   APP_ID         componente interativo (default: site.jota.gamejota.main)
#   VEGA_SDK_PATH  raiz do Vega SDK (default: $HOME/vega/sdk/vega-sdk/main/2.0.15159)
#   VPKG           caminho de um .vpkg específico (default: último em
#                  vega-app/build/armv7-release/*.vpkg)
#   VEGA_APP_DIR   diretório do app (default: <repo>/vega-app)
#
# Passos: vda connect -> install-app -> launch-app (deixa o app aberto).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

APP_DIR="${VEGA_APP_DIR:-$REPO_ROOT/vega-app}"
VEGA_SDK_PATH="${VEGA_SDK_PATH:-$HOME/vega/sdk/vega-sdk/main/2.0.15159}"
FIRE_TV_HOST="${FIRE_TV_HOST:-}"
VEGA_SERIAL="${VEGA_SERIAL:-}"
APP_ID="${APP_ID:-site.jota.gamejota.main}"
VPKG="${VPKG:-}"

VDA="$VEGA_SDK_PATH/bin/tools/vda"
VEGA_CLI="$VEGA_SDK_PATH/bin/kepler"

if [[ ! -x "$VDA" ]]; then
  echo "ERRO: vda não encontrado em $VDA (defina VEGA_SDK_PATH)" >&2
  exit 1
fi
if [[ ! -x "$VEGA_CLI" ]]; then
  echo "ERRO: CLI vega não encontrada em $VEGA_CLI (defina VEGA_SDK_PATH)" >&2
  exit 1
fi

if [[ -z "$VPKG" ]]; then
  for candidate in "$APP_DIR"/build/armv7-release/*.vpkg; do
    if [[ -f "$candidate" ]]; then
      VPKG="$candidate"
    fi
  done
fi
if [[ -z "$VPKG" || ! -f "$VPKG" ]]; then
  echo "ERRO: .vpkg não encontrado. Rode scripts/vega/build-vega-app.sh ou defina VPKG." >&2
  exit 1
fi

# Conecta no device (TCP/IP do VDA) quando o host foi informado.
if [[ -n "$FIRE_TV_HOST" ]]; then
  echo "==> vda connect $FIRE_TV_HOST"
  "$VDA" connect "$FIRE_TV_HOST"
fi

if [[ -z "$VEGA_SERIAL" ]]; then
  if [[ -n "$FIRE_TV_HOST" ]]; then
    VEGA_SERIAL="$FIRE_TV_HOST"
  else
    VEGA_SERIAL="$("$VDA" devices | awk 'NR>1 && $2=="device" {print $1; exit}')"
    if [[ -z "$VEGA_SERIAL" ]]; then
      echo "ERRO: nenhum device conectado. Defina FIRE_TV_HOST=<ip>:5555." >&2
      exit 1
    fi
  fi
fi

echo "==> aguardando device $VEGA_SERIAL"
timeout 30 "$VDA" -s "$VEGA_SERIAL" wait-for-device || {
  echo "ERRO: device $VEGA_SERIAL não ficou online (pareamento/ADB habilitado?)" >&2
  exit 1
}

echo "==> instalando $VPKG em $VEGA_SERIAL"
"$VEGA_CLI" device install-app -d "$VEGA_SERIAL" -p "$VPKG"

echo "==> abrindo $APP_ID"
"$VEGA_CLI" device launch-app -d "$VEGA_SERIAL" -a "$APP_ID"

echo "==> app aberto na TV ($APP_ID). Deixe o proxy HTTP (:8088) no ar para o QR e o Selkies."
