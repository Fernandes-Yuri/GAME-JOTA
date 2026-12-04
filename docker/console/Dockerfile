FROM ghcr.io/selkies-project/selkies/desktop:2.2.1-ubuntu26.04

ARG DEBIAN_FRONTEND=noninteractive
ARG UBOL_VERSION
ARG PPSSPP_URL
ARG PPSSPP_SHA256
ARG RPCS3_URL
ARG RPCS3_SHA256

USER 0

# Segue o contrato rootless/fakeroot da imagem Selkies para atualizações apt.
RUN selkies-privileged-files release
USER 1000
SHELL ["/usr/bin/fakeroot", "--", "/bin/sh", "-c"]

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates curl jq luanti luanti-game-minetest \
        openssh-server pcsx2 python3 rclone supertuxkart \
        unzip wget wmctrl xdotool \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /opt/game-jota/bin /opt/game-jota/extensions/ubolite \
        /opt/game-jota/hub /opt/game-jota/config \
        /mnt/game-jota/roms /mnt/game-jota/firmware /mnt/game-jota/saves

# uBO Lite é montado unpacked no Chromium. O tag é fixado pelo workflow.
RUN test -n "${UBOL_VERSION}" \
    && curl --fail --location --retry 3 \
      "https://github.com/uBlockOrigin/uBOL-home/releases/download/${UBOL_VERSION}/uBOLite_${UBOL_VERSION}.chromium.zip" \
      -o /tmp/ubolite.zip \
    && unzip -q /tmp/ubolite.zip -d /opt/game-jota/extensions/ubolite \
    && rm -f /tmp/ubolite.zip \
    && test -f /opt/game-jota/extensions/ubolite/manifest.json

# PPSSPP não está no Ubuntu 26.04; usamos o AppImage oficial verificado.
RUN test -n "${PPSSPP_URL}" \
    && test -n "${PPSSPP_SHA256}" \
    && curl --fail --location --retry 3 "${PPSSPP_URL}" -o /opt/game-jota/bin/ppsspp.AppImage \
    && echo "${PPSSPP_SHA256}  /opt/game-jota/bin/ppsspp.AppImage" | sha256sum -c - \
    && chmod 0755 /opt/game-jota/bin/ppsspp.AppImage \
    && printf '#!/bin/sh\nexec /opt/game-jota/bin/ppsspp.AppImage --appimage-extract-and-run "$@"\n' \
      > /opt/game-jota/bin/ppsspp \
    && chmod 0755 /opt/game-jota/bin/ppsspp \
    && ln -s /opt/game-jota/bin/ppsspp /usr/local/bin/ppsspp

# RPCS3 não publica pacote estável no Ubuntu; usamos AppImage oficial verificada.
RUN test -n "${RPCS3_URL}" \
    && test -n "${RPCS3_SHA256}" \
    && curl --fail --location --retry 3 "${RPCS3_URL}" -o /opt/game-jota/bin/rpcs3.AppImage \
    && echo "${RPCS3_SHA256}  /opt/game-jota/bin/rpcs3.AppImage" | sha256sum -c - \
    && chmod 0755 /opt/game-jota/bin/rpcs3.AppImage \
    && ln -s /opt/game-jota/bin/rpcs3.AppImage /usr/local/bin/rpcs3

COPY console-hub/ /opt/game-jota/hub/
COPY docker/console/config/ /opt/game-jota/config/
COPY docker/console/bin/ /opt/game-jota/bin/
COPY docker/console/autostart/ /etc/xdg/autostart/

USER 0
SHELL ["/bin/sh", "-c"]
RUN selkies-privileged-files restore \
    && mkdir -p /run/sshd \
    && chown root:root /run/sshd \
    && chmod 0755 /run/sshd \
    && ssh-keygen -A \
    && find /etc/ssh/ssh_config.d -type f -exec chmod 0644 {} + 2>/dev/null || true

RUN chmod 0755 /opt/game-jota/bin/* \
    && chmod 0644 /etc/xdg/autostart/game-jota-hub.desktop \
    && mkdir -p /home/ubuntu/.config/ppsspp/PSP/SYSTEM \
        /home/ubuntu/.config/PCSX2/inis \
        /home/ubuntu/.config/rpcs3/input_configs/global \
    && cp /opt/game-jota/config/ppsspp-controls.ini /home/ubuntu/.config/ppsspp/PSP/SYSTEM/controls.ini \
    && cp /opt/game-jota/config/pcsx2.ini /home/ubuntu/.config/PCSX2/inis/PCSX2.ini \
    && cp /opt/game-jota/config/rpcs3-keyboard.yml /home/ubuntu/.config/rpcs3/input_configs/global/Default.yml \
    && chown -R ubuntu:ubuntu /home/ubuntu/.config /mnt/game-jota

ENV GAME_JOTA_LIBRARY_ROOT=/mnt/game-jota \
    GAME_JOTA_HUB_URL=http://127.0.0.1:8090 \
    SELKIES_MODE=websockets \
    SELKIES_ENABLE_BASIC_AUTH=false \
    SELKIES_ENABLE_RESIZE=true \
    SELKIES_FRAMERATE=60 \
    SELKIES_VIDEO_BITRATE=12000

ENTRYPOINT ["/opt/game-jota/bin/console-entrypoint.sh"]
