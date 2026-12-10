FROM ghcr.io/selkies-project/selkies/desktop:2.2.1-ubuntu26.04
USER root
ENV DEBIAN_FRONTEND=noninteractive NVIDIA_DRIVER_CAPABILITIES=all
ARG RPCS3_URL=https://github.com/RPCS3/rpcs3-binaries-linux/releases/download/build-33afa21ffc9df88724b54fe610661dff569353ef/rpcs3-v0.0.44-20769-33afa21f_linux64.AppImage
ARG RPCS3_SHA256=cc909abb22212567910f169816b6cfbeee79f8c902da32ee04239f58af80e352
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates curl libvulkan1 mesa-vulkan-drivers vulkan-tools \
    openssh-server unzip rclone python3 util-linux x11-xserver-utils xvfb xauth \
    libasound2t64 libpulse0 libxkbcommon0 libxkbcommon-x11-0 libxcb-cursor0 \
    libxcb-icccm4 libxcb-image0 libxcb-keysyms1 libxcb-render-util0 \
    && install -d -o root -g root -m 0755 /run/sshd && ssh-keygen -A && rm -f /etc/ssh/ssh_host_* \
    && rm -rf /var/lib/apt/lists/*
RUN curl -fL --retry 3 "$RPCS3_URL" -o /tmp/rpcs3.AppImage \
    && echo "$RPCS3_SHA256  /tmp/rpcs3.AppImage" | sha256sum -c - \
    && chmod +x /tmp/rpcs3.AppImage \
    && cd /opt && /tmp/rpcs3.AppImage --appimage-extract >/dev/null \
    && mv squashfs-root rpcs3 && rm /tmp/rpcs3.AppImage
COPY sync-ps3-r2.sh launch-rpcs3.sh ps3-control extract-game.py /usr/local/bin/
RUN chmod 755 /usr/local/bin/sync-ps3-r2.sh /usr/local/bin/launch-rpcs3.sh /usr/local/bin/ps3-control /usr/local/bin/extract-game.py \
    && mkdir -p /home/ubuntu/PS3/games /home/ubuntu/Desktop /root/Desktop /etc/xdg/autostart \
    && printf '[Desktop Entry]\nName=RPCS3\nExec=/usr/local/bin/launch-rpcs3.sh\nIcon=rpcs3\nTerminal=false\nType=Application\nCategories=Game;\n' > /etc/xdg/autostart/rpcs3.desktop \
    && cp /etc/xdg/autostart/rpcs3.desktop /home/ubuntu/Desktop/RPCS3.desktop \
    && cp /etc/xdg/autostart/rpcs3.desktop /root/Desktop/RPCS3.desktop \
    && chmod +x /home/ubuntu/Desktop/RPCS3.desktop /root/Desktop/RPCS3.desktop \
    && chown -R ubuntu:ubuntu /home/ubuntu/PS3 /home/ubuntu/Desktop
