#!/usr/bin/env bash
set -euo pipefail

# Diagnóstico rápido via SSH na GPU recém-criada:
# 1) nvidia-smi / NVENC
# 2) Selkies WebRTC escutando localmente
# 3) Espaço em /dev/shm (tmpfs em RAM)
# 4) Suporte a user namespaces / bwrap / Flatpak (para Sober)

STATE_DIR="${STATE_DIR:-$HOME/.cache/game-jota}"
SSH_KEY="${VAST_SSH_KEY:-$HOME/.ssh/id_vast_jota}"

if [ ! -f "$STATE_DIR/active_ssh" ]; then
  echo "Erro: $STATE_DIR/active_ssh não encontrado. Rode up-poc.sh primeiro." >&2
  exit 1
fi

read -r SSH_HOST SSH_PORT < "$STATE_DIR/active_ssh"

ssh -i "$SSH_KEY" \
  -o StrictHostKeyChecking=accept-new \
  -o ConnectTimeout=10 \
  -p "$SSH_PORT" "root@${SSH_HOST}" '
set -e
echo "=== 1. GPU / NVIDIA-SMI ==="
nvidia-smi --query-gpu=name,driver_version,memory.total,memory.free --format=csv,noheader || true

echo "=== 2. MEMÓRIA & /dev/shm (RAM tmpfs) ==="
free -h
df -h /dev/shm

echo "=== 3. PORTAS LOCAIS (SELKIES) ==="
ss -tlnp 2>/dev/null | grep -E ":8080|:3000|:8081" || netstat -tlnp 2>/dev/null | grep -E ":8080|:3000|:8081" || true

echo "=== 4. TESTE USER NAMESPACES / BWRAP / FLATPAK ==="
if unshare -r true 2>/dev/null; then
  echo "unshare -r: OK (user namespaces liberados)"
else
  echo "unshare -r: BLOCKED (Flatpak/bwrap pode exigir fallback)"
fi
command -v flatpak >/dev/null 2>&1 && flatpak --version || echo "flatpak: não instalado ainda"
command -v xdotool >/dev/null 2>&1 && echo "xdotool: OK" || echo "xdotool: não instalado ainda"
'
