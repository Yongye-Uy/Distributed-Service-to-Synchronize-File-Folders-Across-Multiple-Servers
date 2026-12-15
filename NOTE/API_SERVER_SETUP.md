# Mission 2 File Sync · API server (#5)

Use six Ubuntu 24.04 LTS servers on the same private network. The commands assume you sign in as `ubuntu`. Use your servers' private IP addresses and fill in your own passwords.

## Setup order

1. Generate the SSH key on Server #5 using Step 1 below.
2. Follow the [storage guide](STORAGE_SERVER_SETUP.md) on Servers #2, #3, and #4.
3. Follow the [database guide](DATABASE_SERVER_SETUP.md) on Server #6.
4. Return here for Step 2 onward, then follow the [web guide](WEBSITE_SERVER_SETUP.md) on Server #1.

| Server | Role | Incoming TCP access |
| --- | --- | --- |
| #1 | Web | 80 and 443 from browsers for public HTTPS |
| #2 | Main storage | 22 from #5 |
| #3 | Standby storage | 22 from #5 |
| #4 | Archive storage | 22 from #5 |
| #5 | API (coordinator) | 8080 from #1 |
| #6 | PostgreSQL | 5432 from #5 |

Keep administrative SSH access on port 22 from your admin IP. Use the servers' private IPv4 addresses for connections between servers. Apply the table's rules in your cloud or OS firewall. On Lightsail, use the OS firewall for private traffic. [Ubuntu firewall commands](https://ubuntu.com/server/docs/security-firewall/)

## 1. Generate the storage SSH key

Generate one SSH key pair on the API server. Use the same public key on all three storage servers.

```bash
mkdir -p ~/.ssh
chmod 700 ~/.ssh
ssh-keygen -t ed25519 -f ~/.ssh/filesync_storage -N '' -C filesync-coordinator
cat ~/.ssh/filesync_storage.pub
```

Copy the printed line starting with `ssh-ed25519` for the [storage setup](STORAGE_SERVER_SETUP.md). The `.pub` file is the public key you share. Keep the private key `~/.ssh/filesync_storage` on Server #5.

## 2. Trust and test the three storage servers

On Server #5, open `filesync_known_hosts`. This file lets the API recognize each storage server. Use the host keys you copied while signed in to the storage servers.

```bash
nano ~/.ssh/filesync_known_hosts
```

Add one line per server. Start with its private IP, then a space, then the host key from that server. The host key already starts with `ssh-ed25519`.

```text
MAIN_PRIVATE_IP ssh-ed25519 MAIN_HOST_KEY
STANDBY_PRIVATE_IP ssh-ed25519 STANDBY_HOST_KEY
ARCHIVE_PRIVATE_IP ssh-ed25519 ARCHIVE_HOST_KEY
```

From Server #5, test one storage server at a time. Replace `STORAGE_PRIVATE_IP` with Main's private IP first, then repeat for Standby and Archive. The command uses the API's private key and checks the server against the trusted host list. [SFTP command reference](https://man.openbsd.org/sftp.1)

```bash
sftp -i ~/.ssh/filesync_storage -o IdentitiesOnly=yes -o BatchMode=yes \
  -o UserKnownHostsFile="$HOME/.ssh/filesync_known_hosts" \
  -o StrictHostKeyChecking=yes file-sync@STORAGE_PRIVATE_IP
```

When you see the `sftp>` prompt, run these two commands. A new storage directory can be empty.

```text
ls /var/file-sync
exit
```

## 3. Build the API

Install Go and build the coordinator. Use your Mission 2 repository URL. If you already copied the project to the server, use that directory for the build. [Go installation on Ubuntu](https://ubuntu.com/developers/docs/howto/go-setup/)

```bash
sudo apt update
sudo apt install -y git snapd curl cron openssl
sudo snap install go --classic
/snap/bin/go version
git clone https://github.com/Yongye-Uy/Distributed-Service-to-Synchronize-File-Folders-Across-Multiple-Servers.git ~/mission2
cd ~/mission2/server-5-coordinator
/snap/bin/go build -o coordinator .
sudo install -m 755 coordinator /usr/local/bin/filesync-coordinator
```

## 4. Configure and start the API

Paste the certificate from the [database setup](DATABASE_SERVER_SETUP.md) into `db.crt`. Then copy the example to `.env` in the API folder and fill in your settings.

```bash
mkdir -p ~/.config/filesync
nano ~/.config/filesync/db.crt
cd ~/mission2/server-5-coordinator
cp -i .env.example .env
chmod 600 .env
nano .env
```

- Replace the example private IPs with your servers' IPs. Keep `:8080` in `HTTP_ADDR`. The three `_SSH_IP` fields use port 22 automatically.
- Put the database password from Server #6 in `PGPASSWORD`. Run `openssl rand -hex 16` to create a separate password for `ADMIN_PASSWORD`. The API creates the first admin when it starts with an empty database.
- Keep the certificate and SSH paths from the example if you followed the earlier steps. The SSH fields point to files on Server #5.

See [`.env.example`](../server-5-coordinator/.env.example) for the full template. If you cloned to a different folder, use that path in both the service and cron commands below.

Install the service and check the API. A successful health check returns `{"status":"ok"}`.

```bash
sudo tee /etc/systemd/system/filesync-api.service >/dev/null <<'EOF'
[Unit]
Description=File Sync API
Wants=network-online.target
After=network-online.target

[Service]
User=ubuntu
EnvironmentFile=/home/ubuntu/mission2/server-5-coordinator/.env
ExecStart=/usr/local/bin/filesync-coordinator
Restart=on-failure

[Install]
WantedBy=multi-user.target
EOF
sudo systemctl daemon-reload
sudo systemctl enable filesync-api
sudo systemctl restart filesync-api
curl -fsS http://API_PRIVATE_IP:8080/api/health
```

## 5. Schedule replication

Enable replication every three minutes.

```bash
sudo tee /etc/cron.d/filesync >/dev/null <<'EOF'
*/3 * * * * ubuntu set -a && . /home/ubuntu/mission2/server-5-coordinator/.env && /usr/bin/flock -n /home/ubuntu/.config/filesync/sync.lock /usr/local/bin/filesync-coordinator sync-pending >> /home/ubuntu/.config/filesync/sync.log 2>&1
EOF
sudo systemctl enable --now cron
```

## Check the logs

```bash
sudo journalctl -u filesync-api -n 30 --no-pager
tail -n 30 ~/.config/filesync/sync.log
```
