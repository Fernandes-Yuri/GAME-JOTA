#!/usr/bin/env bash
set -euo pipefail

# Busca GPUs disponíveis no Vast.ai priorizando Brasil (BR) e fallback US.
# Não cria nem cobra nada.

VASTAI_BIN="${VASTAI_BIN:-$HOME/.local/bin/vastai}"
MAX_DPH="${MAX_DPH:-0.25}"
MIN_REL="${MIN_REL:-0.95}"
MIN_UP="${MIN_UP:-80}"
MIN_DOWN="${MIN_DOWN:-150}"

if ! command -v "$VASTAI_BIN" >/dev/null 2>&1; then
  echo "Erro: vastai CLI não encontrado em $VASTAI_BIN" >&2
  exit 1
fi

echo "=== Ofertas BRASIL (BR) — <= \$${MAX_DPH}/hr ==="
"$VASTAI_BIN" search offers \
  "geolocation=BR rentable=true num_gpus=1 reliability>=${MIN_REL} inet_up>=${MIN_UP} inet_down>=${MIN_DOWN} dph<=${MAX_DPH}" \
  -o "dph+" || true

echo ""
echo "=== Fallback US (verified) — <= \$0.20/hr (top 5) ==="
"$VASTAI_BIN" search offers \
  "geolocation=US rentable=true verified=true num_gpus=1 reliability>=0.98 inet_up>=100 dph<=0.20" \
  -o "dph+" | head -n 12 || true
