#!/usr/bin/env bash
set -euo pipefail

# Cria uma instância GPU efêmera no Vast.ai com Selkies NVIDIA EGL (WebRTC + NVENC).
# Nenhuma porta pública de streaming é aberta: acesso exclusivo via túnel SSH.

if [ $# -lt 1 ]; then
  echo "Uso: $0 <OFFER_ID>" >&2
  exit 1
fi

OFFER_ID="$1"
VASTAI_BIN="${VASTAI_BIN:-$HOME/.local/bin/vastai}"
IMAGE="${SELKIES_IMAGE:-ghcr.io/selkies-project/selkies/desktop:2.2.1-ubuntu26.04}"
DISK_GB="${DISK_GB:-16}"
STATE_DIR="${STATE_DIR:-$HOME/.cache/game-jota}"
INSTANCE_FILE="$STATE_DIR/active_instance_id"

mkdir -p "$STATE_DIR"

if [ -f "$INSTANCE_FILE" ]; then
  EXISTING_ID="$(cat "$INSTANCE_FILE")"
  echo "Aviso: já existe instância registrada em $INSTANCE_FILE ($EXISTING_ID)." >&2
  echo "Rode destroy-poc.sh antes de subir outra para evitar cobrança duplicada." >&2
  exit 1
fi

echo "Criando instância Vast.ai a partir da oferta $OFFER_ID..."
echo "Imagem: $IMAGE | Disco: ${DISK_GB}GB | Modo: WebRTC NVENC (sem porta pública)"

CREATE_OUT="$("$VASTAI_BIN" create instance "$OFFER_ID" \
  --image "$IMAGE" \
  --disk "$DISK_GB" \
  --ssh \
  --direct \
  --cancel-unavail \
  --label "game-jota-poc" \
  --onstart-cmd "export DEBIAN_FRONTEND=noninteractive; if [ ! -x /usr/sbin/sshd ]; then apt-get update -qq && apt-get install -y -qq openssh-server >/dev/null; fi; mkdir -p /run/sshd; chown root:root /run/sshd; chmod 755 /run/sshd; ssh-keygen -A >/dev/null 2>&1 || true; chmod 644 /etc/ssh/ssh_config.d/* 2>/dev/null || true; /usr/sbin/sshd; if [ -x /etc/container-entrypoint.sh ]; then nohup env SELKIES_ENABLE_BASIC_AUTH=false SELKIES_FRAMERATE=60 SELKIES_VIDEO_BITRATE=8000 /etc/container-entrypoint.sh >/var/log/selkies-container.log 2>&1 </dev/null & fi" \
  --env "-e SELKIES_MODE=websockets -e SELKIES_ENCODER=nvh264enc -e SELKIES_ENABLE_RESIZE=true -e SELKIES_FRAMERATE=60 -e SELKIES_VIDEO_BITRATE=8000" \
  --raw)"

INSTANCE_ID="$(printf '%s' "$CREATE_OUT" | python3 -c 'import sys,json; d=json.load(sys.stdin); print(d.get("new_contract",""))')"

if [ -z "$INSTANCE_ID" ]; then
  echo "Erro ao extrair new_contract da resposta:" >&2
  echo "$CREATE_OUT" >&2
  exit 1
fi

printf '%s\n' "$INSTANCE_ID" > "$INSTANCE_FILE"
echo "Instância criada: ID=$INSTANCE_ID (salvo em $INSTANCE_FILE)"
echo "Aguardando status running e endpoint SSH..."

for i in $(seq 1 40); do
  INFO="$("$VASTAI_BIN" show instance "$INSTANCE_ID" --raw 2>/dev/null || true)"
  STATUS="$(printf '%s' "$INFO" | python3 -c 'import sys,json
try:
  d=json.load(sys.stdin)
  if isinstance(d, list) and d: d=d[0]
  print(d.get("actual_status",""))
except Exception:
  print("")')"
  SSH_HOST="$(printf '%s' "$INFO" | python3 -c 'import sys,json
try:
  d=json.load(sys.stdin)
  if isinstance(d, list) and d: d=d[0]
  ports=d.get("ports") or {}
  direct_ip=d.get("public_ipaddr") or ""
  direct_port=((ports.get("22/tcp") or [{}])[0]).get("HostPort","")
  print(direct_ip if (direct_ip and direct_port) else d.get("ssh_host",""))
except Exception:
  print("")')"
  SSH_PORT="$(printf '%s' "$INFO" | python3 -c 'import sys,json
try:
  d=json.load(sys.stdin)
  if isinstance(d, list) and d: d=d[0]
  ports=d.get("ports") or {}
  direct_ip=d.get("public_ipaddr") or ""
  direct_port=((ports.get("22/tcp") or [{}])[0]).get("HostPort","")
  print(direct_port if (direct_ip and direct_port) else d.get("ssh_port",""))
except Exception:
  print("")')"

  echo "  [$i/40] status=${STATUS:-pending} ssh=${SSH_HOST:-?}:${SSH_PORT:-?}"
  if [ "$STATUS" = "running" ] && [ -n "$SSH_HOST" ] && [ -n "$SSH_PORT" ]; then
    printf '%s %s\n' "$SSH_HOST" "$SSH_PORT" > "$STATE_DIR/active_ssh"
    echo ""
    echo "Instância pronta! Próximos passos:"
    echo "  1) Probe:  $(dirname "$0")/probe-gpu-env.sh"
    echo "  2) Túnel:  $(dirname "$0")/tunnel.sh"
    echo "  3) Parar:  $(dirname "$0")/destroy-poc.sh"
    exit 0
  fi
  sleep 5
done

echo "Timeout aguardando instância $INSTANCE_ID ficar running. Verifique ou destrua com destroy-poc.sh." >&2
exit 1
