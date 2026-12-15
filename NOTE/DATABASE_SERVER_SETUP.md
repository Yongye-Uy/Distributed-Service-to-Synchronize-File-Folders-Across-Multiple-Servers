# Mission 2 File Sync · Database server (#6)

Use Ubuntu 24.04 LTS and sign in as `ubuntu`. Replace `DB_PRIVATE_IP` with this server's private IPv4 address and `API_PRIVATE_IP` with Server #5's private IPv4 address. Allow TCP 5432 from Server #5.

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

Open `postgresql.conf` and add the line below at the end. Replace `DB_PRIVATE_IP` with this server's private IP. In Nano, press **Ctrl+O**, **Enter**, then **Ctrl+X** to save and exit.

```bash
sudo nano /etc/postgresql/16/main/postgresql.conf
```

```ini
listen_addresses = 'localhost,DB_PRIVATE_IP'
```

Open `pg_hba.conf` and add this line at the end. Replace `API_PRIVATE_IP` with Server #5's private IP. The rule allows the API server to sign in with the `filesync` password over Ubuntu's built-in TLS. [Ubuntu PostgreSQL setup](https://ubuntu.com/server/docs/install-and-configure-postgresql/)

```bash
sudo nano /etc/postgresql/16/main/pg_hba.conf
```

```text
hostssl filesync filesync API_PRIVATE_IP/32 scram-sha-256
```

## 3. Restart PostgreSQL and check it

```bash
sudo systemctl restart postgresql
pg_isready -h DB_PRIVATE_IP -p 5432
```

When `pg_isready` says **accepting connections**, continue with the [API setup](API_SERVER_SETUP.md#2-save-the-storage-server-host-keys). The API runs the [SQL migration files](../server-5-coordinator/migrations) on startup to create or update the tables.
