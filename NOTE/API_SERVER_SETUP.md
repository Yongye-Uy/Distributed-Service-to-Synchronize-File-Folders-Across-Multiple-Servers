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

## 2. Save the storage server host keys

In `.env`, the storage IPs tell the API where to connect. The API's private SSH key lets it sign in. Each storage server's host key lets the API verify that it reached the right server. Save those three host keys once. [OpenSSH host key format](https://man.openbsd.org/sshd.8#SSH_KNOWN_HOSTS_FILE_FORMAT)

```bash
nano ~/.ssh/filesync_known_hosts
```

Add one line per server. Start with its private IP, then a space, then the host key from that server. The host key already starts with `ssh-ed25519`.

```text
MAIN_PRIVATE_IP ssh-ed25519 MAIN_HOST_KEY
STANDBY_PRIVATE_IP ssh-ed25519 STANDBY_HOST_KEY
ARCHIVE_PRIVATE_IP ssh-ed25519 ARCHIVE_HOST_KEY
```

## 3. Build the API

Install Go and build the coordinator. Use your Mission 2 repository URL. If you already copied the project to the server, use that directory for the build. [Go installation on Ubuntu](https://ubuntu.com/developers/docs/howto/go-setup/)

```bash
sudo apt update
sudo apt install -y git snapd curl
sudo snap install go --classic
/snap/bin/go version
git clone https://github.com/Yongye-Uy/Distributed-Service-to-Synchronize-File-Folders-Across-Multiple-Servers.git ~/mission2
cd ~/mission2/server-5-coordinator
/snap/bin/go build -o coordinator .
sudo install -m 755 coordinator /usr/local/bin/filesync-coordinator
```

## 4. Configure and start the API

Copy the [example](../server-5-coordinator/.env.example) to `.env` in the API folder and open it.

```bash
cd ~/mission2/server-5-coordinator
cp -i .env.example .env
chmod 600 .env
nano .env
```

1. Replace the example IPs with your servers' private IPs. Keep `:8080` in `HTTP_ADDR`.
2. Put the password you created for PostgreSQL's `filesync` user in `PGPASSWORD`. Leave `PGSSLMODE=require` for Ubuntu's built-in TLS on the private network.
3. Choose a separate password of at least 10 characters for `ADMIN_PASSWORD`. Use it with `ADMIN_USERNAME` to sign into the website. Put both passwords inside the single quotes in the template and choose passwords without single quotes.

Keep the SSH paths as shown if you followed Steps 1 and 2. Save with **Ctrl+O**, **Enter**, then **Ctrl+X**.

Open the service file. This tells Ubuntu to start the API using your `.env`.

```bash
sudo nano /etc/systemd/system/filesync-api.service
```

Paste the following and save. If you cloned the repo somewhere else, use that path for `EnvironmentFile`.

```ini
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
```

Start the API. It runs the SQL migrations and creates the first website admin automatically. Replace `API_PRIVATE_IP` in the last command. A successful health check returns `{"status":"ok"}`.

```bash
sudo systemctl daemon-reload
sudo systemctl enable filesync-api
sudo systemctl restart filesync-api
curl -fsS http://API_PRIVATE_IP:8080/api/health
```

The API syncs pending files every three minutes while it runs. If you set up `/etc/cron.d/filesync` using the old guide, move that file out of `/etc/cron.d` after updating the API.

After setting up the website, open **Servers** as an admin and check that Main, Standby, and Archive show **Online**.

## Check the logs

```bash
sudo journalctl -u filesync-api -n 30 --no-pager
```
