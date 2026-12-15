# Mission 2 File Sync · Web server (#1)

Use Ubuntu 24.04 LTS and sign in as `ubuntu`. Finish the [API setup](API_SERVER_SETUP.md) first. Replace the uppercase placeholders with your Mission 2 repository URL, the API server's private IP, and your web domain or public IP as needed.

## 1. Build the web app

```bash
sudo apt update
sudo apt install -y git snapd curl
sudo snap install go --classic
git clone https://github.com/Yongye-Uy/Distributed-Service-to-Synchronize-File-Folders-Across-Multiple-Servers.git ~/mission2
cd ~/mission2/server-1-web
/snap/bin/go build -o web .
sudo install -m 755 web /usr/local/bin/filesync-web
```

## 2. Start the web service

Replace `API_PRIVATE_IP` before installing the service.

```bash
sudo tee /etc/systemd/system/filesync-web.service >/dev/null <<'EOF'
[Unit]
Description=File Sync Web
Wants=network-online.target
After=network-online.target

[Service]
DynamicUser=yes
Environment=HTTP_ADDR=127.0.0.1:8000
Environment=COORDINATOR_URL=http://API_PRIVATE_IP:8080
ExecStart=/usr/local/bin/filesync-web
Restart=on-failure

[Install]
WantedBy=multi-user.target
EOF
sudo systemctl daemon-reload
sudo systemctl enable --now filesync-web
curl -fsS http://127.0.0.1:8000/api/health
```

## 3. Enable HTTPS or use a private demo

For public HTTPS, point your domain's DNS A record to Server #1's public IP and allow TCP 80 and 443. Install Caddy to proxy the web app and obtain the HTTPS certificate. [Caddy automatic HTTPS](https://caddyserver.com/docs/automatic-https)

```bash
sudo apt install -y caddy
sudo tee /etc/caddy/Caddyfile >/dev/null <<'EOF'
YOUR_WEB_DOMAIN {
    reverse_proxy 127.0.0.1:8000
}
EOF
sudo caddy validate --config /etc/caddy/Caddyfile
sudo systemctl reload caddy
```

Open `https://YOUR_WEB_DOMAIN`.

### Private demo without a domain

Skip Caddy and keep ports 80 and 443 closed. In Server #5's `api.env`, add `SECURE_COOKIE=false` and run `sudo systemctl restart filesync-api`. On your computer, run the following and leave the session open while using `http://127.0.0.1:8000`.

```bash
ssh -N -L 127.0.0.1:8000:127.0.0.1:8000 ubuntu@WEB_PUBLIC_IP
```

Remove `SECURE_COOKIE=false` and restart the API before switching the demo to public HTTPS.

## 4. Test file sync

1. Sign in as `admin` with the password from the [API setup](API_SERVER_SETUP.md#4-configure-and-start-the-api).
2. Upload a small file to a drive. Open **Servers** and check that it appears on **Main**.
3. Wait for the next three-minute run or use **Sync now**. Check for the file on **Standby** and its saved version on **Archive**.
4. Download the file to confirm it opens.

## Check the web logs

```bash
sudo journalctl -u filesync-web -n 30 --no-pager
```
