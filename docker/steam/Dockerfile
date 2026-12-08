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
        xterm \
        zenity \
    && mkdir -p /run/sshd \
    && curl -fsSL -o /tmp/steam.deb https://cdn.fastly.steamstatic.com/client/installer/steam.deb \
    && (dpkg -i /tmp/steam.deb || apt-get install -f -y --no-install-recommends) \
    && rm -f /tmp/steam.deb \
    && rm -rf /var/lib/apt/lists/*

# Desktop shortcut + autostart so Steam opens automatically on screen
RUN mkdir -p /home/ubuntu/Desktop /etc/xdg/autostart \
    && printf '[Desktop Entry]\nName=Steam\nComment=Play Steam games\nExec=/usr/bin/steam %%U\nIcon=steam\nTerminal=false\nType=Application\nCategories=Game;\n' > /home/ubuntu/Desktop/Steam.desktop \
    && cp /home/ubuntu/Desktop/Steam.desktop /etc/xdg/autostart/steam.desktop \
    && chmod +x /home/ubuntu/Desktop/Steam.desktop /etc/xdg/autostart/steam.desktop \
    && chown -R ubuntu:ubuntu /home/ubuntu/Desktop
