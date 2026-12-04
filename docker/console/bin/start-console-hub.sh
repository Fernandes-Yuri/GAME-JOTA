#!/usr/bin/env bash
set -euo pipefail

export GAME_JOTA_LIBRARY_ROOT="${GAME_JOTA_LIBRARY_ROOT:-/mnt/game-jota}"
export GAME_JOTA_HUB_HOST="127.0.0.1"
export GAME_JOTA_HUB_PORT="8090"

python3 /opt/game-jota/hub/server.py >>/tmp/game-jota-hub.log 2>&1 &

for _attempt in $(seq 1 50); do
  if curl --fail --silent http://127.0.0.1:8090/api/health >/dev/null; then
    break
  fi
  sleep 0.2
done

exec google-chrome-stable \
  --app=http://127.0.0.1:8090/ \
  --start-fullscreen \
  --no-first-run \
  --disable-session-crashed-bubble \
  --disable-features=Translate \
  --disable-extensions-except=/opt/game-jota/extensions/ubolite \
  --load-extension=/opt/game-jota/extensions/ubolite
