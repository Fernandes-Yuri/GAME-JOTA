#!/usr/bin/env bash
set -euo pipefail

# Instala e prepara o Sober (Roblox) apontando 100% dos dados de sessão para RAM (/dev/shm).
# Também instala xdotool para validar a ponte de injeção remota de input (base para o Controle PWA).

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
set -euo pipefail

RAM_SESSION="/dev/shm/game-jota-session"
mkdir -p "$RAM_SESSION/data" "$RAM_SESSION/config" "$RAM_SESSION/cache"
chmod 700 "$RAM_SESSION"

echo "=== Instalando flatpak + xdotool (leve) ==="
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq flatpak xdotool dbus-x11 >/dev/null

echo "=== Testando Flathub (--user em RAM) ==="
export XDG_DATA_HOME="$RAM_SESSION/data"
export XDG_CONFIG_HOME="$RAM_SESSION/config"
export XDG_CACHE_HOME="$RAM_SESSION/cache"

flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
echo "Instalando org.vinegarhq.Sober (--user)..."
flatpak install --user -y --noninteractive flathub org.vinegarhq.Sober

echo "=== Testando ponte de input remota (xdotool no DISPLAY=:0) ==="
DISPLAY=:0 xdotool getdisplaygeometry || echo "Aviso: verifique variável DISPLAY do Selkies"

echo ""
echo "Sober pronto em RAM ($RAM_SESSION)."
echo "Para iniciar no desktop Selkies:"
echo "  DISPLAY=:0 XDG_DATA_HOME=$RAM_SESSION/data XDG_CONFIG_HOME=$RAM_SESSION/config XDG_CACHE_HOME=$RAM_SESSION/cache flatpak run org.vinegarhq.Sober"
'
