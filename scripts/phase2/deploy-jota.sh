#!/usr/bin/env bash
set -euo pipefail

# Sincroniza orchestrator/, pwa-controller/, scripts/r2/ e scripts/bootstrap-vm.sh
# para o homelab e configura os serviços systemd --user:
#   game-jota-orchestrator.service  (HTTPS :8787 — APIs + PWA)
#   game-jota-stream-proxy.service  (HTTP  :8088 — APIs + Selkies HTTP/WS)
# Uso: JOTA_HOST=pihole ./scripts/phase2/deploy-jota.sh

JOTA_HOST="${JOTA_HOST:-pihole}"
REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
REMOTE_DIR="~/game-jota"

echo "1/5 Sincronizando código para ${JOTA_HOST}:${REMOTE_DIR}..."
ssh -o BatchMode=yes "$JOTA_HOST" "rm -rf ${REMOTE_DIR}/orchestrator ${REMOTE_DIR}/pwa-controller ${REMOTE_DIR}/scripts/r2 && mkdir -p ${REMOTE_DIR}/orchestrator ${REMOTE_DIR}/pwa-controller ${REMOTE_DIR}/scripts/r2 ~/.config/game-jota ~/.config/systemd/user"
tar -C "${REPO_ROOT}" --exclude='__pycache__' --exclude='.pytest_cache' -czf - \
  orchestrator pwa-controller scripts/r2 scripts/bootstrap-vm.sh \
  | ssh -o BatchMode=yes "$JOTA_HOST" "tar -C ${REMOTE_DIR} -xzf - && chmod +x ${REMOTE_DIR}/scripts/bootstrap-vm.sh ${REMOTE_DIR}/scripts/r2/upload-library.sh"

echo "2/5 Instalando dependências no venv do homelab via uv..."
ssh -o BatchMode=yes "$JOTA_HOST" "~/.local/bin/uv pip install --python ~/game-jota/.venv/bin/python -r ~/game-jota/orchestrator/requirements.txt"

echo "3/5 Encerrando sessão antiga (best-effort) e configurando TLS + env + serviços..."
ssh -o BatchMode=yes "$JOTA_HOST" '
set -euo pipefail
# Encerra sessão que esteja rodando no deploy anterior (provider local/vm).
curl -sk -m 5 -X POST https://127.0.0.1:8787/api/session/stop >/dev/null 2>&1 || true

LAN_IP="$(hostname -I | awk "{print \$1}")"
if [ ! -f ~/.config/game-jota/cert.pem ] || [ ! -f ~/.config/game-jota/key.pem ]; then
  openssl req -x509 -newkey rsa:2048 -nodes \
    -keyout ~/.config/game-jota/key.pem \
    -out ~/.config/game-jota/cert.pem \
    -days 825 \
    -subj "/CN=game-jota" \
    -addext "subjectAltName=IP:${LAN_IP},IP:127.0.0.1,DNS:localhost" >/dev/null 2>&1
  chmod 600 ~/.config/game-jota/key.pem
  chmod 644 ~/.config/game-jota/cert.pem
fi

ENV_FILE=~/.config/game-jota/env
if [ ! -f "$ENV_FILE" ]; then
  cat > "$ENV_FILE" << "EOF"
GAME_JOTA_HOST=0.0.0.0
GAME_JOTA_PORT=8787
GAME_JOTA_STREAM_PORT=8088
GAME_JOTA_STREAM_TUNNEL_PORT=18080
GAME_JOTA_TLS=true
GAME_JOTA_PROVIDER=vastai
GAME_JOTA_MOCK_MODE=false
GAME_JOTA_RUNTIME_MODE=docker
GAME_JOTA_MAX_DPH=0.25
GAME_JOTA_REGION=BR
GAME_JOTA_IDLE_TIMEOUT_MIN=20
GAME_JOTA_MAX_SESSION_MIN=150
EOF
fi

# Configuração canônica da Fase 3 (sobrevive a valores antigos de provider local).
set_env() {
  local key="$1" value="$2"
  if grep -q "^${key}=" "$ENV_FILE"; then
    sed -i "s|^${key}=.*|${key}=${value}|" "$ENV_FILE"
  else
    echo "${key}=${value}" >> "$ENV_FILE"
  fi
}
set_env GAME_JOTA_TLS true
set_env GAME_JOTA_PROVIDER vastai
set_env GAME_JOTA_RUNTIME_MODE docker
set_env GAME_JOTA_STREAM_PORT 8088
set_env GAME_JOTA_STREAM_TUNNEL_PORT 18080
set_env GAME_JOTA_STREAM_TLS_PORT 8443
set_env GAME_JOTA_PUBLIC_HOST "$LAN_IP"
set_env GAME_JOTA_CONSOLE_IMAGE ghcr.io/fernandes-yuri/game-jota-console:latest
# Hub do console sobe pelo autostart da imagem; Sober fica opt-in.
set_env GAME_JOTA_AUTO_LAUNCH none
# Segurança financeira explícita: GPU pausada é destruída após 30 min e
# órfãs do projeto são destruídas ao subir o serviço (nunca cargas de terceiros).
set_env GAME_JOTA_PAUSED_TIMEOUT_MIN 30
set_env GAME_JOTA_DESTROY_ORPHANS_ON_START true
sed -i "/^GAME_JOTA_LOCAL_WATCHDOG=/d" "$ENV_FILE"
chmod 600 "$ENV_FILE"

# Certificado TLS confiável (Opção A do plano): se GAME_JOTA_TLS_CERT/KEY
# apontarem para arquivos existentes, eles viram o cert usado pelos serviços.
TRUSTED_CERT="$(grep -E "^GAME_JOTA_TLS_CERT=" "$ENV_FILE" | cut -d= -f2- || true)"
TRUSTED_KEY="$(grep -E "^GAME_JOTA_TLS_KEY=" "$ENV_FILE" | cut -d= -f2- || true)"
if [ -n "${TRUSTED_CERT:-}" ] && [ -n "${TRUSTED_KEY:-}" ] \
   && [ -f "$TRUSTED_CERT" ] && [ -f "$TRUSTED_KEY" ] \
   && [ "$TRUSTED_CERT" != "$HOME/.config/game-jota/cert.pem" ]; then
  install -m 0644 "$TRUSTED_CERT" "$HOME/.config/game-jota/cert.pem"
  install -m 0600 "$TRUSTED_KEY" "$HOME/.config/game-jota/key.pem"
  echo "TLS: certificado confiável aplicado a partir de GAME_JOTA_TLS_CERT"
fi

# O runtime local antigo (kiosk + MJPEG) ocupava :8088; desativa no switch.
systemctl --user disable --now game-jota-livestream.service >/dev/null 2>&1 || true

cat > ~/.config/systemd/user/game-jota-orchestrator.service << "EOF"
[Unit]
Description=GAME-JOTA Multi-Provider Orchestrator & PWA Controller
After=network-online.target

[Service]
Type=simple
WorkingDirectory=%h/game-jota
EnvironmentFile=%h/.config/game-jota/env
ExecStart=%h/game-jota/.venv/bin/uvicorn orchestrator.app:app --host 0.0.0.0 --port 8787 --ssl-certfile %h/.config/game-jota/cert.pem --ssl-keyfile %h/.config/game-jota/key.pem
Restart=always
RestartSec=3

[Install]
WantedBy=default.target
EOF

cat > ~/.config/systemd/user/game-jota-stream-proxy.service << "EOF"
[Unit]
Description=GAME-JOTA Stream Proxy (HTTP :8088 -> orquestrador + Selkies)
After=network-online.target game-jota-orchestrator.service

[Service]
Type=simple
WorkingDirectory=%h/game-jota
EnvironmentFile=%h/.config/game-jota/env
ExecStart=%h/game-jota/.venv/bin/uvicorn orchestrator.stream_proxy:app --host 0.0.0.0 --port 8088
Restart=always
RestartSec=3
Nice=5

[Install]
WantedBy=default.target
EOF

cat > ~/.config/systemd/user/game-jota-stream-proxy-tls.service << "EOF"
[Unit]
Description=GAME-JOTA Stream Proxy TLS :8443 (Selkies Secure Context)
After=network-online.target game-jota-orchestrator.service

[Service]
Type=simple
WorkingDirectory=%h/game-jota
EnvironmentFile=%h/.config/game-jota/env
ExecStart=%h/game-jota/.venv/bin/uvicorn orchestrator.stream_proxy:app --host 0.0.0.0 --port 8443 --ssl-certfile %h/.config/game-jota/cert.pem --ssl-keyfile %h/.config/game-jota/key.pem
Restart=always
RestartSec=3
Nice=5

[Install]
WantedBy=default.target
EOF

systemctl --user daemon-reload
systemctl --user enable game-jota-orchestrator.service game-jota-stream-proxy.service game-jota-stream-proxy-tls.service
systemctl --user restart game-jota-orchestrator.service
systemctl --user restart game-jota-stream-proxy.service
systemctl --user restart game-jota-stream-proxy-tls.service
sleep 4
systemctl --user --no-pager status game-jota-orchestrator.service game-jota-stream-proxy.service game-jota-stream-proxy-tls.service | head -n 24

# Fase 2 — R2: credenciais vivem só no EnvironmentFile (chmod 600).
if grep -q "^R2_ENDPOINT=" "$ENV_FILE" 2>/dev/null \
   && grep -q "^R2_ACCESS_KEY_ID=" "$ENV_FILE" 2>/dev/null \
   && grep -q "^R2_SECRET_ACCESS_KEY=" "$ENV_FILE" 2>/dev/null \
   && grep -q "^R2_BUCKET=" "$ENV_FILE" 2>/dev/null; then
  echo "R2: credenciais presentes (download/upload habilitados)"
else
  echo "AVISO: R2 incompleto — a sessão funcionará sem biblioteca/saves remotos."
fi
'

echo "4/5 Validando HTTPS /health do orquestrador..."
ssh -o BatchMode=yes "$JOTA_HOST" "curl -sk https://127.0.0.1:8787/health && echo"

echo "5/5 Validando proxy HTTP :8088 (health + status + QR PNG)..."
ssh -o BatchMode=yes "$JOTA_HOST" '
set -euo pipefail
curl -fsS http://127.0.0.1:8088/health && echo
curl -fsS http://127.0.0.1:8088/api/status >/dev/null && echo "status OK"
curl -fsS -o /tmp/gj-qr.png http://127.0.0.1:8088/api/qr.png
file /tmp/gj-qr.png | head -n 1
rm -f /tmp/gj-qr.png
echo "=== TLS :8443 (player Selkies/Secure Context) ==="
curl -fskS https://127.0.0.1:8443/health && echo
echo "PROXY_READY"
'
