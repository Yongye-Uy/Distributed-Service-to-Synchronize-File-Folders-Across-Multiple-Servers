#!/bin/sh
set -eu

if [ "$1" = init ]; then
    if [ ! -f /coordinator/storage_key ]; then
        ssh-keygen -q -t ed25519 -N '' -f /coordinator/storage_key
    fi
    : > /coordinator/known_hosts.tmp
    for role in main standby archive; do
        node="/nodes/$role"
        if [ ! -f "$node/host_key" ]; then
            ssh-keygen -q -t ed25519 -N '' -f "$node/host_key"
        fi
        cp /coordinator/storage_key.pub "$node/coordinator.pub"
        chmod 644 "$node/coordinator.pub"
        printf '%s %s\n' "$role" "$(cut -d ' ' -f 1,2 "$node/host_key.pub")" >> /coordinator/known_hosts.tmp
    done
    mv /coordinator/known_hosts.tmp /coordinator/known_hosts
    exit 0
fi

mkdir -p /run/sshd /var/file-sync
chown file-sync:file-sync /var/file-sync
chmod 750 /var/file-sync
exec /usr/sbin/sshd -D -e -h /keys/host_key \
    -o AuthorizedKeysFile=/keys/coordinator.pub \
    -o AllowUsers=file-sync \
    -o PasswordAuthentication=no \
    -o KbdInteractiveAuthentication=no \
    -o DisableForwarding=yes \
    -o 'Subsystem=sftp internal-sftp' \
    -o ForceCommand=internal-sftp
