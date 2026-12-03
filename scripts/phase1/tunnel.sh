#!/usr/bin/env bash
set -euo pipefail

# Abre túnel SSH criptografado do homelab jota para o Selkies WebRTC da GPU.
# Expõe localmente na LAN em 0.0.0.0:${LOCAL_PORT} -> 127.0.0.1:${REMOTE_PORT} na GPU.

STATE_DIR="${STATE_DIR:-$HOME/.cache/game-jota}"
SSH_KEY="${VAST_SSH_KEY:-$HOME/.ssh/id_vast_jota}"
LOCAL_PORT="${LOCAL_PORT:-8080}"
REMOTE_PORT="${REMOTE_PORT:-8080}"

if [ ! -f "$STATE_DIR/active_ssh" ]; then
  echo "Erro: $STATE_DIR/active_ssh não encontrado. Rode up-poc.sh primeiro." >&2
  exit 1
fi

read -r SSH_HOST SSH_PORT < "$STATE_DIR/active_ssh"

echo "Abrindo túnel SSH: LAN:${LOCAL_PORT} -> GPU(${SSH_HOST}:${SSH_PORT}) 127.0.0.1:${REMOTE_PORT}"
echo "Pressione Ctrl+C para encerrar o túnel (lembre de rodar destroy-poc.sh para parar a cobrança)."

exec ssh -i "$SSH_KEY" \
  -o StrictHostKeyChecking=accept-new \
  -o ServerAliveInterval=15 \
  -o ServerAliveCountMax=3 \
  -o ExitOnForwardFailure=yes \
  -N \
  -L "0.0.0.0:${LOCAL_PORT}:127.0.0.1:${REMOTE_PORT}" \
  -p "$SSH_PORT" "root@${SSH_HOST}"
