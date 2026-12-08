FROM ghcr.io/selkies-project/selkies/desktop:2.2.1-ubuntu26.04

USER root

ENV DEBIAN_FRONTEND=noninteractive

RUN dpkg --add-architecture i386 \
    && apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        libasound2-plugins:i386 \
        libgl1:i386 \
        libgl1-mesa-dri:i386 \
        libglx-mesa0:i386 \
        libsdl2-2.0-0:i386 \
        libvulkan1 \
        libvulkan1:i386 \
        mesa-vulkan-drivers \
        mesa-vulkan-drivers:i386 \
        openssh-server \
        vulkan-tools \
        x11-xserver-utils \
        xterm \
        zenity \
    && mkdir -p /run/sshd \
    && ssh-keygen -A \
    && sed -i 's/^#\?PermitRootLogin.*/PermitRootLogin yes/' /etc/ssh/sshd_config \
    && curl -fsSL -o /tmp/steam.deb https://cdn.fastly.steamstatic.com/client/installer/steam.deb \
    && (dpkg -i /tmp/steam.deb || apt-get install -f -y --no-install-recommends) \
    && rm -f /tmp/steam.deb \
    && rm -rf /var/lib/apt/lists/*

# Wrapper that always launches Steam as non-root user 'ubuntu'
RUN printf '#!/usr/bin/env bash\nset -e\nDISP="${DISPLAY:-:20}"\nif [ "$(id -u)" -eq 0 ]; then\n  xhost +SI:localuser:ubuntu >/dev/null 2>&1 || xhost +local: >/dev/null 2>&1 || true\n  mkdir -p /tmp/runtime-ubuntu /home/ubuntu\n  chown ubuntu:ubuntu /tmp/runtime-ubuntu /home/ubuntu\n  chmod 700 /tmp/runtime-ubuntu\n  exec su -s /bin/bash ubuntu -c "export DISPLAY=\"$DISP\" XDG_RUNTIME_DIR=/tmp/runtime-ubuntu HOME=/home/ubuntu; exec /usr/bin/steam $*"\nelse\n  exec /usr/bin/steam "$@"\nfi\n' > /usr/local/bin/launch-steam.sh \
    && chmod +x /usr/local/bin/launch-steam.sh

# Desktop shortcut (for both ubuntu and root) + autostart so Steam opens automatically on screen
RUN mkdir -p /home/ubuntu/Desktop /root/Desktop /etc/xdg/autostart \
    && printf '[Desktop Entry]\nName=Steam\nComment=Play Steam games\nExec=/usr/local/bin/launch-steam.sh %%U\nIcon=steam\nTerminal=false\nType=Application\nCategories=Game;\n' > /etc/xdg/autostart/steam.desktop \
    && cp /etc/xdg/autostart/steam.desktop /home/ubuntu/Desktop/Steam.desktop \
    && cp /etc/xdg/autostart/steam.desktop /root/Desktop/Steam.desktop \
    && chmod +x /etc/xdg/autostart/steam.desktop /home/ubuntu/Desktop/Steam.desktop /root/Desktop/Steam.desktop \
    && chown -R ubuntu:ubuntu /home/ubuntu/Desktop
