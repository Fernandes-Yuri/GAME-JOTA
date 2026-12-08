FROM ghcr.io/selkies-project/selkies/desktop:2.2.1-ubuntu26.04

USER root

ENV DEBIAN_FRONTEND=noninteractive

RUN dpkg --add-architecture i386 \
    && apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        libgl1:i386 \
        libvulkan1 \
        libvulkan1:i386 \
        mesa-vulkan-drivers \
        mesa-vulkan-drivers:i386 \
        steam-installer \
        vulkan-tools \
    && rm -rf /var/lib/apt/lists/*

# Pre-create Steam desktop shortcut for the non-root ubuntu user
RUN mkdir -p /home/ubuntu/Desktop \
    && printf '[Desktop Entry]\nName=Steam\nComment=Play Steam games\nExec=/usr/games/steam %%U\nIcon=steam\nTerminal=false\nType=Application\nCategories=Game;\n' > /home/ubuntu/Desktop/Steam.desktop \
    && chmod +x /home/ubuntu/Desktop/Steam.desktop \
    && chown -R ubuntu:ubuntu /home/ubuntu/Desktop
