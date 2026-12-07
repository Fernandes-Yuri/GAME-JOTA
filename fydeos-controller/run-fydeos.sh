#!/usr/bin/env bash
set -euo pipefail

# Inicia o servidor direto do controle PWA no FydeOS (porta 8787)
DIR="$(cd "$(dirname "$0")" && pwd)"
PORT="${PORT:-8787}"

if [[ "${EUID}" -ne 0 ]]; then
  echo "Execute com sudo:"
  echo "  sudo $0"
  exit 1
fi

# Libera a porta 8787 no firewall do FydeOS/ChromeOS (idempotente)
if command -v iptables >/dev/null 2>&1; then
  iptables -C INPUT -p tcp --dport "$PORT" -j ACCEPT 2>/dev/null || \
    iptables -I INPUT -p tcp --dport "$PORT" -j ACCEPT
fi

# Garante módulo uinput carregado
modprobe uinput 2>/dev/null || true

IP=$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="src") {print $(i+1); exit}}' || echo "<ip-do-stilo>")

echo "============================================================"
echo "GAME-JOTA — Controle Direto (FydeOS)"
echo "Abra no celular: http://${IP}:${PORT}/"
echo "============================================================"

exec python3 "$DIR/server.py" \
  --host 0.0.0.0 \
  --port "$PORT" \
  --pwa-dir "$DIR/pwa-controller" \
  --roblox-right-drag
