# Mission 2 File Sync · Storage servers (#2–#4)

Repeat this guide on Main (#2), Standby (#3), and Archive (#4). Use Ubuntu 24.04 LTS and sign in as `ubuntu`. For cross-region connections, allow incoming TCP 22 from the API server's outgoing public IPv4 address. Keep your administrative SSH access. [Lightsail firewall rules](https://docs.aws.amazon.com/lightsail/latest/userguide/amazon-lightsail-editing-firewall-rules.html)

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
echo 'restrict,command="internal-sftp" ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJgLxvYsT/b1KOmqqwydfeYkBpLLvw1NE1M3wsdVRgTD filesync-coordinator' | sudo -u file-sync tee -a /home/file-sync/.ssh/authorized_keys
sudo chmod 600 /home/file-sync/.ssh/authorized_keys
```

If the key is already in the file, keep one copy. If it is missing the prefix, open the file with `sudo -u file-sync nano /home/file-sync/.ssh/authorized_keys` and add `restrict,command="internal-sftp" ` to the start of the existing line.

## 3. Start SSH and show its fingerprint

Run both commands on this storage server. The first starts SSH now and at boot. The second shows the fingerprint you will compare on the API server.

```bash
sudo systemctl enable --now ssh
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
```

Record the `SHA256:` fingerprint and this server's public IP. Repeat on the other storage servers.

After all three servers are ready, follow the [database guide](DATABASE_SERVER_SETUP.md). Then return to [Step 2 of the API guide](API_SERVER_SETUP.md#2-connect-once-to-each-storage-server).
