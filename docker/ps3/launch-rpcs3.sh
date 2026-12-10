#!/usr/bin/env bash
set -euo pipefail
if [[ $(id -u) -eq 0 ]]; then
    xhost +SI:localuser:ubuntu >/dev/null
    install -d -o ubuntu -g ubuntu -m 700 /tmp/runtime-ubuntu
    # Root can inspect the private ready marker; the desktop user cannot.
    until [[ -f /dev/shm/game-jota-ps3/ready ]]; do sleep 2; done
    exec runuser -u ubuntu -- env HOME=/home/ubuntu XDG_CONFIG_HOME=/home/ubuntu/.config XDG_RUNTIME_DIR=/tmp/runtime-ubuntu DISPLAY="${DISPLAY:-:20}" /usr/local/bin/launch-rpcs3.sh
fi
# Persistent marker is safe to expose and survives pause/resume.
until [[ -f /home/ubuntu/PS3/.ready ]]; do sleep 2; done
export HOME=/home/ubuntu XDG_CONFIG_HOME=/home/ubuntu/.config
cd /home/ubuntu
if [[ ! -d "$HOME/.config/rpcs3/dev_flash/vsh" && -f "$HOME/PS3/firmware/PS3UPDAT.PUP" ]]; then
    /opt/rpcs3/AppRun --installfw "$HOME/PS3/firmware/PS3UPDAT.PUP"
fi
exec /opt/rpcs3/AppRun "$@"
