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
sudo -u file-sync nano /home/file-sync/.ssh/authorized_keys
```

Paste the API's full public key after the prefix shown below. The `authorized_keys` file lets the API sign in as `file-sync`, and the prefix limits the key to SFTP file transfers.

```text
restrict,command="internal-sftp" PASTE_COORDINATOR_PUBLIC_KEY
```

Save the file, then set its permissions.

```bash
sudo chmod 600 /home/file-sync/.ssh/authorized_keys
```

## 2. Start SSH and copy the host key

Start SSH and copy this server's public host key from your admin session. This key identifies the storage server to the API. Keep it with this server's private IP.

```bash
sudo systemctl enable --now ssh
cat /etc/ssh/ssh_host_ed25519_key.pub
```

After all three servers are ready, follow the [database guide](DATABASE_SERVER_SETUP.md). Then return to [Step 2 of the API guide](API_SERVER_SETUP.md#2-trust-and-test-the-three-storage-servers) to record the host keys and test SFTP.
