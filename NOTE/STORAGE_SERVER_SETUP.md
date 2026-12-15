# Mission 2 File Sync · Storage servers (#2–#4)

Repeat this guide on Main (#2), Standby (#3), and Archive (#4). Use Ubuntu 24.04 LTS and sign in as `ubuntu`. Allow TCP 22 from the API server's private IP and keep your administrative SSH access.

First, generate the coordinator's public SSH key in [Step 1 of the API guide](API_SERVER_SETUP.md#1-generate-the-storage-ssh-key).

## 1. Install SSH and create the storage folder

```bash
sudo apt update
sudo apt install -y openssh-server
sudo adduser --disabled-password --gecos "" file-sync
sudo install -d -m 750 -o file-sync -g file-sync /var/file-sync
sudo install -d -m 700 -o file-sync -g file-sync /home/file-sync/.ssh
```

## 2. Add the API's public key

If the key is new to this server, replace `PASTE_API_PUBLIC_KEY_HERE` with the entire line from Server #5, starting with `ssh-ed25519`. Run these commands in the terminal. The prefix limits the API's key to file transfers. [OpenSSH key file format](https://man.openbsd.org/sshd.8#AUTHORIZED_KEYS_FILE_FORMAT)

```bash
echo 'restrict,command="internal-sftp" PASTE_API_PUBLIC_KEY_HERE' | sudo -u file-sync tee -a /home/file-sync/.ssh/authorized_keys
sudo chmod 600 /home/file-sync/.ssh/authorized_keys
```

If the key is already in the file, keep one copy. If it is missing the prefix, open the file with `sudo -u file-sync nano /home/file-sync/.ssh/authorized_keys` and add `restrict,command="internal-sftp" ` to the start of the existing line.

## 3. Start SSH and copy this server's host key

```bash
sudo systemctl enable --now ssh
cat /etc/ssh/ssh_host_ed25519_key.pub
```

Copy the printed host key with this server's private IP. Repeat on the other storage servers.

After all three servers are ready, follow the [database guide](DATABASE_SERVER_SETUP.md). Then return to [Step 2 of the API guide](API_SERVER_SETUP.md#2-save-the-storage-server-host-keys) to record the host keys.
