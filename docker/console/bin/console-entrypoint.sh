#!/usr/bin/env bash
set -euo pipefail

# A Vast.ai pode injetar estas variáveis. Não permita que a imagem Selkies
# reconfigure autenticação SSH ou Basic Auth a partir delas.
unset PUBLIC_KEY SSH_PUBLIC_KEY
export SELKIES_ENABLE_BASIC_AUTH=false

mkdir -p /run/sshd /mnt/game-jota/roms/{psp,ps2,ps3} \
  /mnt/game-jota/firmware /mnt/game-jota/saves/{psp,ps2,ps3}
chown root:root /run/sshd
chmod 0755 /run/sshd
ssh-keygen -A >/dev/null 2>&1 || true
/usr/sbin/sshd

# Não define SELKIES_ENCODER: a imagem base seleciona o pipeline NVENC válido.
exec /etc/container-entrypoint.sh "$@"
