# syntax=docker/dockerfile:1
FROM alpine

RUN apk add --no-cache \
        openssh \
        xvfb x11vnc \
        fluxbox xterm font-dejavu \
    && ssh-keygen -A \
    && echo "root:test" | chpasswd \
    && mkdir -p /root/.vnc \
    && x11vnc -storepasswd test /root/.vnc/passwd

COPY --chmod=755 <<'EOF' /entrypoint.sh
#!/bin/sh
set -e
case "$1" in
    ssh)
        exec /usr/sbin/sshd -D -e -o PermitRootLogin=yes
        ;;
    vnc)
        # For sending files, as root with the same password as VNC
        /usr/sbin/sshd -o PermitRootLogin=yes
        Xvfb :0 -screen 0 1280x800x24 &
        export DISPLAY=:0
        while [ ! -e /tmp/.X11-unix/X0 ]; do sleep 0.1; done
        fluxbox &
        xterm &
        exec x11vnc -display :0 -rfbauth /root/.vnc/passwd -forever -shared
        ;;
    *)
        exec "$@"
        ;;
esac
EOF

EXPOSE 22 5900
ENTRYPOINT ["/entrypoint.sh"]
CMD ["ssh"]
