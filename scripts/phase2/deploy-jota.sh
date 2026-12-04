#!/usr/bin/env bash
set -euo pipefail

# Sincroniza orchestrator/ e pwa-controller/ para o homelab e configura systemd --user.
# Uso: JOTA_HOST=pihole ./scripts/phase2/deploy-jota.sh

JOTA_HOST="${JOTA_HOST:-pihole}"
REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
REMOTE_DIR="~/game-jota"

echo "1/4 Sincronizando código para ${JOTA_HOST}:${REMOTE_DIR}..."
ssh -o BatchMode=yes "$JOTA_HOST" "rm -rf ${REMOTE_DIR}/orchestrator ${REMOTE_DIR}/pwa-controller && mkdir -p ${REMOTE_DIR}/orchestrator ${REMOTE_DIR}/pwa-controller ${REMOTE_DIR}/scripts ~/.config/game-jota ~/.config/systemd/user"
tar -C "${REPO_ROOT}" --exclude='__pycache__' --exclude='.pytest_cache' -czf - orchestrator pwa-controller scripts/bootstrap-vm.sh \
  | ssh -o BatchMode=yes "$JOTA_HOST" "tar -C ${REMOTE_DIR} -xzf - && chmod +x ${REMOTE_DIR}/scripts/bootstrap-vm.sh"

echo "2/4 Instalando dependências no venv do homelab via uv..."
ssh -o BatchMode=yes "$JOTA_HOST" "~/.local/bin/uv pip install --python ~/game-jota/.venv/bin/python -r ~/game-jota/orchestrator/requirements.txt"

echo "3/4 Configurando TLS local + serviço systemd --user (game-jota-orchestrator)..."
ssh -o BatchMode=yes "$JOTA_HOST" '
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

if [ ! -f ~/.config/game-jota/env ]; then
  cat > ~/.config/game-jota/env << "EOF"
GAME_JOTA_HOST=0.0.0.0
GAME_JOTA_PORT=8787
GAME_JOTA_STREAM_PORT=8088
GAME_JOTA_TLS=true
GAME_JOTA_PROVIDER=vastai
GAME_JOTA_MOCK_MODE=false
GAME_JOTA_MAX_DPH=0.25
GAME_JOTA_REGION=BR
GAME_JOTA_IDLE_TIMEOUT_MIN=20
GAME_JOTA_MAX_SESSION_MIN=150
EOF
  chmod 600 ~/.config/game-jota/env
elif ! grep -q "^GAME_JOTA_TLS=" ~/.config/game-jota/env; then
  echo "GAME_JOTA_TLS=true" >> ~/.config/game-jota/env
fi
if grep -q "^GAME_JOTA_RUNTIME_MODE=" ~/.config/game-jota/env; then
  sed -i "s/^GAME_JOTA_RUNTIME_MODE=.*/GAME_JOTA_RUNTIME_MODE=vm/" ~/.config/game-jota/env
else
  echo "GAME_JOTA_RUNTIME_MODE=vm" >> ~/.config/game-jota/env
fi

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

systemctl --user daemon-reload
systemctl --user enable --now game-jota-orchestrator.service
systemctl --user restart game-jota-orchestrator.service
sleep 4
systemctl --user --no-pager status game-jota-orchestrator.service | head -n 12

# Fase 2 — R2: credenciais vivem só no EnvironmentFile (chmod 600).
# Nunca ecoar valores; apenas confirmar presença das quatro variáveis.
chmod 600 ~/.config/game-jota/env 2>/dev/null || true
if grep -q "^R2_ENDPOINT=" ~/.config/game-jota/env 2>/dev/null \
   && grep -q "^R2_ACCESS_KEY_ID=" ~/.config/game-jota/env 2>/dev/null \
   && grep -q "^R2_SECRET_ACCESS_KEY=" ~/.config/game-jota/env 2>/dev/null \
   && grep -q "^R2_BUCKET=" ~/.config/game-jota/env 2>/dev/null; then
  echo "R2: credenciais presentes (download/upload habilitados)"
else
  echo "AVISO: R2 incompleto — a sessão funcionará sem biblioteca/saves remotos."
fi
'

echo "4/4 Validando HTTPS /health no homelab..."
ssh -o BatchMode=yes "$JOTA_HOST" "curl -sk https://127.0.0.1:8787/health && echo"
