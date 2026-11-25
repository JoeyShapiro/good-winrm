setup:
    qemu-img create -f qcow2 testfiles/windows-core-2016.qcow2 20G
    qemu-system-x86_64 \
        -m 2048 \
        -smp 2 \
        -cdrom ~/Downloads/server-2016.iso \
        -drive file=testfiles/windows-core-2016.qcow2,format=qcow2 \
        -boot d

vm:
    qemu-system-x86_64 \
        -machine q35 \
        -m 10100 \
        -smp 6 \
        -drive file=testfiles/windows-core-2016.qcow2,format=qcow2 \
        -net nic -net user,hostfwd=tcp::5985-:5985,hostfwd=tcp::5986-:5986

ssh:
    docker run --rm -it -p 22:22 \
        alpine sh -c 'apk add --no-cache openssh && ssh-keygen -A && echo "root:test" | chpasswd && exec /usr/sbin/sshd -D -e -o PermitRootLogin=yes'

vnc:
    docker run --rm -it -p 5900:5900 \
        alpine sh -c 'apk add --no-cache x11vnc xvfb && (Xvfb :0 -screen 0 1280x800x24 &) && sleep 1 && exec x11vnc -display :0 -passwd test -forever'

build:
    go build ./cmd/good-winrm

release:
    go build -ldflags="-s -w" ./cmd/good-winrm
    GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o good-winrm.windows-x86_64.exe ./cmd/good-winrm
    GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o good-winrm.linux-x86_64 ./cmd/good-winrm
