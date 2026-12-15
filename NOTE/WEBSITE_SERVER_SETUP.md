# Mission 2 File Sync · Web server (#1)

Use Ubuntu 24.04 LTS and sign in as `ubuntu`. Finish the [API setup](API_SERVER_SETUP.md) first. Have the API server's private IP and your web domain or public IP ready.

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

In the web folder, copy the example to `.env` and replace `10.0.0.5` with the API server's private IP. The web app uses port 8080 to reach the API. [Web `.env.example`](../server-1-web/.env.example)

```bash
cd ~/mission2/server-1-web
cp -i .env.example .env
nano .env
```

`/etc/systemd/system/filesync-web.service` is a configuration file you create on Server #1. It tells Ubuntu which program to run, which API address to use, and when to restart the program. [systemd service documentation](https://www.freedesktop.org/software/systemd/man/latest/systemd.service.html)

```bash
sudo nano /etc/systemd/system/filesync-web.service
```

Paste this configuration and save the file. If you cloned to a different folder, use that path in `EnvironmentFile`.

```ini
[Unit]
Description=File Sync Web
Wants=network-online.target
After=network-online.target

[Service]
DynamicUser=yes
EnvironmentFile=/home/ubuntu/mission2/server-1-web/.env
ExecStart=/usr/local/bin/filesync-web
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

Reload the service configuration, then start the web app and enable it at boot.

```bash
sudo systemctl daemon-reload
sudo systemctl enable filesync-web
sudo systemctl restart filesync-web
curl -fsS http://127.0.0.1:8000/api/health
```

## 3. Set up Apache2 and HTTPS

Point your domain's DNS A record to Server #1's public IP and allow incoming TCP ports 80 and 443. Replace `YOUR_WEB_DOMAIN` with your domain name. If you have no domain, use the private demo steps below.

Install Apache2 and forward requests to the web app on `127.0.0.1:8000`. [Apache reverse proxy guide](https://httpd.apache.org/docs/2.4/howto/reverse_proxy.html)

```bash
sudo apt install -y apache2
sudo a2enmod proxy proxy_http
sudo tee /etc/apache2/sites-available/filesync.conf >/dev/null <<'EOF'
<VirtualHost *:80>
    ServerName YOUR_WEB_DOMAIN
    ProxyPass / http://127.0.0.1:8000/
    ProxyPassReverse / http://127.0.0.1:8000/
</VirtualHost>
EOF
sudo a2ensite filesync.conf
sudo apache2ctl configtest
sudo systemctl reload apache2
curl -fsS http://YOUR_WEB_DOMAIN/api/health
```

Once the HTTP health check returns `{"status":"ok"}`, use Certbot to get a Let's Encrypt certificate and redirect HTTP to HTTPS. [Certbot instructions for Apache](https://certbot.eff.org/instructions?ws=apache&os=snap)

```bash
sudo snap install --classic certbot
sudo /snap/bin/certbot --apache --redirect -d YOUR_WEB_DOMAIN
curl -fsS https://YOUR_WEB_DOMAIN/api/health
```

Open `https://YOUR_WEB_DOMAIN`.

### Private demo without a domain

For an SSH-only demo, go straight from Step 2 to the commands below and keep ports 80 and 443 closed. In Server #5's `~/mission2/server-5-coordinator/.env`, add `SECURE_COOKIE=false` and run `sudo systemctl restart filesync-api`. On your computer, run the following and leave the session open while using `http://127.0.0.1:8000`.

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
sudo tail -n 30 /var/log/apache2/error.log
```
