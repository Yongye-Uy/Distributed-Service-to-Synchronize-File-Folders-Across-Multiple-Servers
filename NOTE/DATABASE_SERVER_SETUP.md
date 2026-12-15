# Mission 2 File Sync · Database server (#6)

Use Ubuntu 24.04 LTS and sign in as `ubuntu`. In the database server's firewall, allow TCP 5432 from the API server's public IPv4 address.

## 1. Install PostgreSQL and create the database

Install PostgreSQL and open its terminal.

```bash
sudo apt update
sudo apt install -y postgresql-16
sudo -u postgres psql
```

Run these lines in `psql`. The `\password filesync` command sets the password for the `filesync` login. Enter it twice when prompted, then save it for `PGPASSWORD` on the API server. [PostgreSQL password command](https://www.postgresql.org/docs/16/app-psql.html)

```sql
CREATE ROLE filesync LOGIN;
\password filesync
CREATE DATABASE filesync OWNER filesync;
\l filesync
\q
```

`OWNER filesync` gives that login ownership of its database so the API can create tables. The `\l filesync` command shows the owner. A separate database grant is redundant. The local `sudo -u postgres psql` command uses Ubuntu's OS account authentication. [PostgreSQL privileges](https://www.postgresql.org/docs/16/ddl-priv.html)

## 2. Allow the API server to connect

Open `postgresql.conf` and add the line below at the end. In Nano, press **Ctrl+O**, **Enter**, then **Ctrl+X** to save and exit.

```bash
sudo nano /etc/postgresql/16/main/postgresql.conf
```

```ini
listen_addresses = '0.0.0.0'
```

Open `pg_hba.conf` and add this line at the end. Replace `API_PUBLIC_IP` with the API server's public IPv4 address. The `/32` allows just that address. [Ubuntu PostgreSQL setup](https://ubuntu.com/server/docs/install-and-configure-postgresql/)

```bash
sudo nano /etc/postgresql/16/main/pg_hba.conf
```

```text
hostssl filesync filesync API_PUBLIC_IP/32 scram-sha-256
```

## 3. Restart PostgreSQL and check it

```bash
sudo systemctl restart postgresql
pg_isready -h 127.0.0.1
```

When `pg_isready` says **accepting connections**, put this database server's public IP in `PGHOST` during the [API setup](API_SERVER_SETUP.md). The API runs the [SQL migration files](../server-5-coordinator/migrations) at startup.
