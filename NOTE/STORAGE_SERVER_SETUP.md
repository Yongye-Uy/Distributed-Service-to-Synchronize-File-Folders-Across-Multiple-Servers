# Mission 2 File Sync · Storage servers (#2–#4)

Repeat this guide on Main (#2), Standby (#3), and Archive (#4). Use Ubuntu 24.04 LTS and sign in as `ubuntu`. Allow TCP 22 from the API server's private IP and keep your administrative SSH access.

First, generate the coordinator's public SSH key in [Step 1 of the API guide](API_SERVER_SETUP.md#1-generate-the-storage-ssh-key).

## 1. Create the storage account and install the API key

```bash
sudo apt update
sudo apt install -y openssh-server
sudo adduser --disabled-password --gecos "" file-sync
sudo install -d -m 750 -o file-sync -g file-sync /var/file-sync
sudo install -d -m 700 -o file-sync -g file-sync /home/file-sync/.ssh
```

Open the `authorized_keys` file in Nano.

```bash
sudo -u file-sync nano /home/file-sync/.ssh/authorized_keys
```

**Inside Nano**, paste one line with the prefix below, a space, and the full public key you copied from the API. If you already pasted the key on its own, add the prefix at the start of that same line. The prefix limits the key to SFTP file transfers. [OpenSSH key file format](https://man.openbsd.org/sshd.8#AUTHORIZED_KEYS_FILE_FORMAT)

```text
restrict,command="internal-sftp" PASTE_COORDINATOR_PUBLIC_KEY
```

Press **Ctrl+O**, then **Enter** to save. Press **Ctrl+X** to return to the terminal, then set the file permissions.

```bash
sudo chmod 600 /home/file-sync/.ssh/authorized_keys
```

## 2. Start SSH and copy the host key

Start SSH and display this storage server's public host key. The `cat` command only prints the key. Copy its output and keep it with this storage server's private IP.

```bash
sudo systemctl enable --now ssh
cat /etc/ssh/ssh_host_ed25519_key.pub
```

The same API public key goes into `authorized_keys` on all three storage servers. Each storage server has its own host key, which goes into `filesync_known_hosts` on the API server.

After all three servers are ready, follow the [database guide](DATABASE_SERVER_SETUP.md). Then return to [Step 2 of the API guide](API_SERVER_SETUP.md#2-trust-and-test-the-three-storage-servers) to record the host keys and test SFTP.
