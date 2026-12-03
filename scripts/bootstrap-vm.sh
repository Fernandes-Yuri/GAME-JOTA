#!/usr/bin/env bash
set -euo pipefail

# Bootstrap universal e idempotente para qualquer VM Linux (Ubuntu/Debian) com GPU NVIDIA.
# Compatível com Vast.ai KVM VM, Magalu Cloud, RunPod VM, AWS/GCP ou servidor local.
# Sobe Selkies 2.2.1 com --privileged --gpus all (liberando bwrap/Flatpak e uinput nativos)
# e instala/inicia o Sober (Roblox) de forma 100% oficial com sessão em RAM (tmpfs).

SELKIES_IMAGE="${SELKIES_IMAGE:-ghcr.io/selkies-project/selkies/desktop:2.2.1-ubuntu26.04}"
CONTAINER_NAME="game-jota-desktop"
AUTO_LAUNCH="${GAME_JOTA_AUTO_LAUNCH:-sober}"

echo "[bootstrap-vm] 1/4 Verificando GPU e Docker..."
nvidia-smi --query-gpu=name,driver_version --format=csv,noheader || true

if ! command -v docker >/dev/null 2>&1; then
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -qq
  apt-get install -y -qq docker.io curl ca-certificates >/dev/null
  systemctl enable --now docker >/dev/null 2>&1 || service docker start || true
fi

if ! docker info 2>/dev/null | grep -qi nvidia; then
  export DEBIAN_FRONTEND=noninteractive
  curl -fsSL https://nvidia.github.io/libnvidia-container/gpgkey | gpg --dearmor --yes -o /usr/share/keyrings/nvidia-container-toolkit-keyring.gpg
  curl -s -L https://nvidia.github.io/libnvidia-container/stable/deb/nvidia-container-toolkit.list \
    | sed 's#deb https://#deb [signed-by=/usr/share/keyrings/nvidia-container-toolkit-keyring.gpg] https://#g' \
    > /etc/apt/sources.list.d/nvidia-container-toolkit.list
  apt-get update -qq
  apt-get install -y -qq nvidia-container-toolkit >/dev/null
  nvidia-ctk runtime configure --runtime=docker >/dev/null 2>&1 || true
  systemctl restart docker >/dev/null 2>&1 || service docker restart || true
fi

echo "[bootstrap-vm] 2/4 Preparando tmpfs executável em RAM para sessão..."
mkdir -p /mnt/game-jota-ram
if ! mountpoint -q /mnt/game-jota-ram; then
  mount -t tmpfs -o size=3G,exec,mode=0777 tmpfs /mnt/game-jota-ram
fi

echo "[bootstrap-vm] 3/4 Subindo container Selkies (com /tmp/.X11-unix compartilhado)..."
if docker ps -a --format '{{.Names}}' | grep -qx "$CONTAINER_NAME"; then
  if ! docker ps --format '{{.Names}}' | grep -qx "$CONTAINER_NAME"; then
    docker start "$CONTAINER_NAME" >/dev/null
  fi
else
  docker run -d \
    --name "$CONTAINER_NAME" \
    --privileged \
    --gpus all \
    --net=host \
    --shm-size=4g \
    -v /tmp/.X11-unix:/tmp/.X11-unix:rw \
    -v /mnt/game-jota-ram:/mnt/session:rw \
    -e SELKIES_ENABLE_BASIC_AUTH=false \
    -e SELKIES_ENABLE_RESIZE=true \
    -e SELKIES_FRAMERATE=60 \
    -e SELKIES_VIDEO_BITRATE=8000 \
    "$SELKIES_IMAGE" >/dev/null
fi

echo "[bootstrap-vm] Aguardando Selkies responder em 127.0.0.1:8080..."
for i in $(seq 1 30); do
  c1="$(curl -sk -o /dev/null -w '%{http_code}' --max-time 2 http://127.0.0.1:8080/ 2>/dev/null || true)"
  c2="$(curl -sk -o /dev/null -w '%{http_code}' --max-time 2 https://127.0.0.1:8080/ 2>/dev/null || true)"
  if [ "$c2" = "200" ]; then
    echo "SELKIES_READY_HTTPS"
    break
  fi
  if [ "$c1" = "200" ]; then
    echo "SELKIES_READY_HTTP"
    break
  fi
  sleep 2
done

if [ "$AUTO_LAUNCH" = "sober" ]; then
  echo "[bootstrap-vm] 4/4 Instalando e iniciando Sober (Flatpak oficial direto no host VM) em RAM..."
  export DEBIAN_FRONTEND=noninteractive
  if ! command -v flatpak >/dev/null 2>&1 || ! command -v dbus-run-session >/dev/null 2>&1; then
    apt-get update -qq && apt-get install -y -qq flatpak bubblewrap dbus-x11 >/dev/null
  fi
  docker exec -u root "$CONTAINER_NAME" bash -lc "DISPLAY=:20 xhost + >/dev/null 2>&1 || true" || true
  flatpak remote-add --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo >/dev/null 2>&1 || true
  if ! flatpak info org.vinegarhq.Sober >/dev/null 2>&1; then
    flatpak install -y --noninteractive flathub org.vinegarhq.Sober >/dev/null
  fi
  mkdir -p /mnt/game-jota-ram/host-sober/config/sober /root/.var/app
  ln -sfn /mnt/game-jota-ram/host-sober /root/.var/app/org.vinegarhq.Sober
  if [ ! -f /mnt/game-jota-ram/host-sober/config/sober/config.json ]; then
    printf '{"allow_gamepad_permission":true,"use_opengl":false,"enable_hidpi":true,"use_libsecret":false}\n' \
      > /mnt/game-jota-ram/host-sober/config/sober/config.json
  fi
  flatpak override --device=all org.vinegarhq.Sober >/dev/null 2>&1 || true
  if ! pgrep -f "org.vinegarhq.Sober" >/dev/null 2>&1; then
    setsid env DISPLAY=:20 dbus-run-session -- flatpak run \
      --device=all \
      --filesystem=/tmp/.X11-unix \
      --env=WEBKIT_DISABLE_DMABUF_RENDERER=1 \
      --env=GSK_RENDERER=cairo \
      --env=GDK_BACKEND=x11 \
      org.vinegarhq.Sober >/tmp/host-sober.log 2>&1 </dev/null &
  fi
fi

echo "[bootstrap-vm] CONCLUIDO"
