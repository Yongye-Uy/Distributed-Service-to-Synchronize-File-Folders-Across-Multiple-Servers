# Mission 2 File Sync · Web server (#1)

Use Ubuntu 24.04 LTS and sign in as `ubuntu`. Finish the [API setup](API_SERVER_SETUP.md) first. Have the API and website servers' public IPv4 addresses ready.

## 1. Build the web app

```bash
sudo apt update
sudo apt install -y git snapd curl
sudo snap install go --classic
git clone https://github.com/Yongye-Uy/Distributed-Service-to-Synchronize-File-Folders-Across-Multiple-Servers.git ~/mission2
cd ~/mission2/server-1-web
/snap/bin/go build -o web .
```

## 2. Start the web app

In the web folder, copy the example to `.env` and set `COORDINATOR_IP` to the API server's public IP. Leave the local address as shown. Apache and the Go web app run on the same server. [Web `.env.example`](../server-1-web/.env.example)

```bash
cd ~/mission2/server-1-web
cp -i .env.example .env
nano .env
```

Load `.env` and start the web app in the background. Run these commands again after rebooting.

```bash
set -a
. ./.env
set +a
nohup ./web > web.log 2>&1 &
```

## 3. Set up Apache2

Install Apache2 and open its default site configuration.

```bash
sudo apt install -y apache2
sudo a2enmod proxy proxy_http
sudo nano /etc/apache2/sites-available/000-default.conf
```

Add these two lines inside the existing `<VirtualHost *:80>` block, just above `</VirtualHost>`. Save with **Ctrl+O**, **Enter**, then **Ctrl+X**. [Apache reverse proxy guide](https://httpd.apache.org/docs/2.4/howto/reverse_proxy.html)

```apache
ProxyPass / http://127.0.0.1:8000/
ProxyPassReverse / http://127.0.0.1:8000/
```

```bash
sudo apache2ctl configtest
sudo systemctl restart apache2
curl -fsS http://127.0.0.1/api/health
```

Allow TCP 80 from your test computer's public IP in the web server's firewall. Open `http://WEB_PUBLIC_IP` in your browser. Use a test login and sample files over HTTP.

## 4. Test file sync

1. Sign in as `admin` with the password from the [API setup](API_SERVER_SETUP.md#4-configure-and-start-the-api).
2. Upload a small file to a drive. Open **Servers** and check that it appears on **Main**.
3. Wait for the next three-minute run or use **Sync now**. Check for the file on **Standby** and its saved version on **Archive**.
4. Download the file to confirm it opens.

## Check the web logs

```bash
tail -n 30 web.log
sudo tail -n 30 /var/log/apache2/error.log
```
