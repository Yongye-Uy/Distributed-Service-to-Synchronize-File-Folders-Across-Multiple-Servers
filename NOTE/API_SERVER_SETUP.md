# Mission 2 File Sync · API server (#5)

Use six Ubuntu 24.04 LTS servers. Sign in as `ubuntu` and use public IPv4 addresses for connections between servers.

## Setup order

1. Generate the SSH key on Server #5 using Step 1 below.
2. Follow the [storage guide](STORAGE_SERVER_SETUP.md) on Servers #2, #3, and #4.
3. Follow the [database guide](DATABASE_SERVER_SETUP.md) on Server #6.
4. Return here for Step 2 onward, then follow the [web guide](WEBSITE_SERVER_SETUP.md) on Server #1.

| Server | Role | Incoming TCP access |
| --- | --- | --- |
| #1 | Web | 80 from your test computer's public IP |
| #2 | Main storage | 22 from the API's public IP |
| #3 | Standby storage | 22 from the API's public IP |
| #4 | Archive storage | 22 from the API's public IP |
| #5 | API (coordinator) | 8080 from the web server's public IP |
| #6 | PostgreSQL | 5432 from the API's public IP |

In Lightsail, set the rules under **Networking → IPv4 Firewall**. Keep your existing admin SSH access. This homework demo uses unencrypted HTTP for the browser and web-to-API traffic. Use test passwords and sample files. [Lightsail firewall rules](https://docs.aws.amazon.com/lightsail/latest/userguide/amazon-lightsail-editing-firewall-rules.html)

## 1. Generate the storage SSH key

Generate one SSH key pair on the API server. Use the same public key on all three storage servers.

```bash
mkdir -p ~/.ssh
chmod 700 ~/.ssh
ssh-keygen -t ed25519 -f ~/.ssh/filesync_storage -N '' -C filesync-coordinator
cat ~/.ssh/filesync_storage.pub
```

Copy the printed line starting with `ssh-ed25519` for the [storage setup](STORAGE_SERVER_SETUP.md). The `.pub` file is the public key you share. Keep the private key `~/.ssh/filesync_storage` on Server #5.

## 2. Connect once to each storage server

From the API server, run this command once for each storage server. Replace `STORAGE_PUBLIC_IP` with its public IPv4 address.

```bash
sftp -o HostKeyAlgorithms=ssh-ed25519 -i ~/.ssh/filesync_storage file-sync@STORAGE_PUBLIC_IP
```

Compare the `SHA256:` fingerprint to the one you printed on that storage server. If they match, type `yes`. At the `sftp>` prompt, type `exit`. OpenSSH saves the host key in `~/.ssh/known_hosts` for the API to use. The `.env` IP tells the API where to connect, and the host key verifies which server answered. [OpenSSH host key checking](https://man.openbsd.org/ssh_config#StrictHostKeyChecking)

Use these storage addresses in `.env` if they still match your instances.

```ini
MAIN_SSH_IP=13.212.241.122
STANDBY_SSH_IP=13.229.53.132
ARCHIVE_SSH_IP=54.254.230.46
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
```

## 4. Configure and start the API

Copy the [example](../server-5-coordinator/.env.example) to `.env` in the API folder and open it.

```bash
cd ~/mission2/server-5-coordinator
cp -i .env.example .env
chmod 600 .env
nano .env
```

1. Set `PGHOST` to the database's public IP. Set `MAIN_SSH_IP`, `STANDBY_SSH_IP`, and `ARCHIVE_SSH_IP` to the same public IPs you used in Step 2.
2. Put the PostgreSQL password in `PGPASSWORD`. Keep `PGSSLMODE=require` to encrypt the database connection using Ubuntu's built-in TLS.
3. Choose a separate password of at least 10 characters for `ADMIN_PASSWORD`. Use it with `ADMIN_USERNAME` to sign into the website. Put both passwords inside the single quotes in the template and choose passwords without single quotes.

Set `HTTP_ADDR=0.0.0.0:8080` and `SECURE_COOKIE=false` for the HTTP demo. Use `SSH_KNOWN_HOSTS=/home/ubuntu/.ssh/known_hosts` for Step 2. Save with **Ctrl+O**, **Enter**, then **Ctrl+X**.

Load `.env` and start the API in the background. It runs migrations, creates the first website admin, and syncs pending files every three minutes.

```bash
set -a
. ./.env
set +a
nohup ./coordinator > api.log 2>&1 &
```

`nohup` keeps the API running when you disconnect. Run the start commands again after a reboot. If you installed an earlier scheduled job, move `/etc/cron.d/filesync` out of that directory.

After setting up the website, open **Servers** as an admin and check that Main, Standby, and Archive show **Online**.

## Check the logs

```bash
tail -n 30 api.log
```
