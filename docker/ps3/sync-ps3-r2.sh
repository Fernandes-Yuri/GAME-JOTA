#!/usr/bin/env bash
set -euo pipefail
umask 077
STATE=/dev/shm/game-jota-ps3
ROOT=/home/ubuntu/.config/rpcs3
SAVES="$ROOT/dev_hdd0/home/00000001/savedata"
mkdir -p "$STATE" "$SAVES" /home/ubuntu/PS3/games
exec 9>"$STATE/sync.lock"
flock -w 120 9
[[ -s "$STATE/rclone.conf" && -s "$STATE/settings.json" ]]
export RCLONE_CONFIG="$STATE/rclone.conf"
readarray -t settings < <(python3 -c 'import json; d=json.load(open("/dev/shm/game-jota-ps3/settings.json")); print(d["bucket"]); print(d["game_key"])')
remote="r2:${settings[0]}"
case "${1:-}" in
restore)
    # A resumed container keeps its working saves; never overwrite them with R2.
    if [[ ! -f /home/ubuntu/PS3/.restored ]]; then
        rclone copy "$remote/ps3/saves/current/" "$SAVES" --retries 3
        touch /home/ubuntu/PS3/.restored
    fi
    key="${settings[1]}"
    mkdir -p /home/ubuntu/PS3/games/.downloads
    archive="/home/ubuntu/PS3/games/.downloads/$(basename "$key")"
    if [[ ! -d /home/ubuntu/PS3/games/current ]]; then
        rclone copyto "$remote/$key" "$archive" --retries 3
        case "$archive" in
            *.zip|*.ZIP) extract-game.py "$archive" /home/ubuntu/PS3/games/current; rm -f "$archive" ;;
            *) mkdir -p /home/ubuntu/PS3/games/current; mv "$archive" /home/ubuntu/PS3/games/current/ ;;
        esac
    fi
    # The firmware is supplied by the user, outside the image.
    rclone copy "$remote/ps3/firmware/" /home/ubuntu/PS3/firmware --retries 3
    chown -R ubuntu:ubuntu /home/ubuntu/PS3 "$ROOT"
    if [[ ! -f "$ROOT/config.yml" ]]; then
        printf 'Video:\n  Renderer: Vulkan\n' > "$ROOT/config.yml"
        chown ubuntu:ubuntu "$ROOT/config.yml"
    fi
    touch /home/ubuntu/PS3/.ready
    chmod 644 /home/ubuntu/PS3/.ready
    touch "$STATE/ready"
    ;;
save)
    # Never upload an uninitialized directory over the remote saves.
    [[ -f /home/ubuntu/PS3/.restored ]] || exit 0
    rclone copy "$SAVES" "$remote/ps3/saves/current/" --retries 3 --timeout 30s
    ;;
*) echo 'Usage: sync-ps3-r2.sh restore|save' >&2; exit 2 ;;
esac
