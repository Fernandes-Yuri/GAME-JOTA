#!/usr/bin/env bash
set -euo pipefail

# Limpa sessão em RAM na GPU (best-effort), destrói a instância no Vast.ai
# e valida que 0 instâncias restaram ativas.

VASTAI_BIN="${VASTAI_BIN:-$HOME/.local/bin/vastai}"
STATE_DIR="${STATE_DIR:-$HOME/.cache/game-jota}"
SSH_KEY="${VAST_SSH_KEY:-$HOME/.ssh/id_vast_jota}"
INSTANCE_ID="${1:-}"

if [ -z "$INSTANCE_ID" ] && [ -f "$STATE_DIR/active_instance_id" ]; then
  INSTANCE_ID="$(cat "$STATE_DIR/active_instance_id")"
fi

if [ -z "$INSTANCE_ID" ]; then
  echo "Nenhum INSTANCE_ID informado ou salvo em $STATE_DIR/active_instance_id."
  echo "Verificando instâncias ativas na conta:"
  "$VASTAI_BIN" show instances
  exit 0
fi

# 1. Limpeza best-effort da sessão em RAM antes de destruir
if [ -f "$STATE_DIR/active_ssh" ]; then
  read -r SSH_HOST SSH_PORT < "$STATE_DIR/active_ssh"
  echo "Limpando /dev/shm/game-jota-session na GPU (best-effort)..."
  ssh -i "$SSH_KEY" \
    -o StrictHostKeyChecking=accept-new \
    -o ConnectTimeout=5 \
    -p "$SSH_PORT" "root@${SSH_HOST}" \
    'rm -rf /dev/shm/game-jota-session 2>/dev/null || true' || true
fi

# 2. Destruir instância (para cobrança de GPU e disco imediatamente)
echo "Destruindo instância Vast.ai ID=$INSTANCE_ID..."
printf 'y\n' | "$VASTAI_BIN" destroy instance "$INSTANCE_ID"

rm -f "$STATE_DIR/active_instance_id" "$STATE_DIR/active_ssh"

# 3. Verificação obrigatória pós-destroy
echo ""
echo "=== Verificando instâncias restantes ==="
"$VASTAI_BIN" show instances

echo ""
echo "=== Saldo atual ==="
"$VASTAI_BIN" show user --raw | python3 -c 'import sys,json; d=json.load(sys.stdin); print({k:d.get(k) for k in ("credit","balance") if k in d})'
