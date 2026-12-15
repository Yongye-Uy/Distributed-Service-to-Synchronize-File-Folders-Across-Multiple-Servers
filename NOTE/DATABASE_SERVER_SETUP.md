# Mission 2 File Sync · Database server (#6)

Use Ubuntu 24.04 LTS and sign in as `ubuntu`. Replace `DB_PRIVATE_IP` with this server's private IPv4 address and `API_PRIVATE_IP` with Server #5's private IPv4 address. Allow TCP 5432 from Server #5.

## 1. Install PostgreSQL and create the database

Install PostgreSQL 16 and generate a database password. Keep the generated value for the [API setup](API_SERVER_SETUP.md#4-configure-and-start-the-api).

```bash
sudo apt update
sudo apt install -y postgresql-16 openssl
openssl rand -hex 24
sudo -u postgres psql
```

Run the following inside `psql`. Enter the generated password twice when prompted.

```sql
CREATE ROLE filesync LOGIN;
\password filesync
CREATE DATABASE filesync OWNER filesync;
\q
```

## 2. Configure database access

Run this command on Server #6 to create both TLS files for the database's private IP. TLS encrypts the connection between the API and PostgreSQL.

```bash
sudo -u postgres openssl req -x509 -newkey rsa:2048 -sha256 -nodes -days 365 \
  -subj '/CN=filesync-db' -addext 'subjectAltName=IP:DB_PRIVATE_IP' \
  -keyout /var/lib/postgresql/filesync-db.key \
  -out /var/lib/postgresql/filesync-db.crt
sudo chmod 600 /var/lib/postgresql/filesync-db.key
```

Open `postgresql.conf`. Add these settings at the end of the file.

```bash
sudo nano /etc/postgresql/16/main/postgresql.conf
```

```ini
listen_addresses = 'localhost,DB_PRIVATE_IP'
ssl = on
ssl_cert_file = '/var/lib/postgresql/filesync-db.crt'
ssl_key_file = '/var/lib/postgresql/filesync-db.key'
```

- `ssl_cert_file` points to the public certificate. The API uses a copy of this file to verify the database's identity.
- `ssl_key_file` points to the matching private key. PostgreSQL uses it to prove its identity. Keep it on Server #6.

Open `pg_hba.conf` and add the rule below at the end. It allows the coordinator to log in over TLS. [PostgreSQL TLS documentation](https://www.postgresql.org/docs/16/ssl-tcp.html)

```bash
sudo nano /etc/postgresql/16/main/pg_hba.conf
```

```text
hostssl filesync filesync API_PRIVATE_IP/32 scram-sha-256
```

## 3. Start PostgreSQL and copy its certificate

```bash
sudo systemctl enable postgresql
sudo systemctl restart postgresql
pg_isready -h DB_PRIVATE_IP -p 5432
sudo cat /var/lib/postgresql/filesync-db.crt
```

Copy the complete certificate, including the `BEGIN CERTIFICATE` and `END CERTIFICATE` lines, for the API setup.

Continue with the [API setup](API_SERVER_SETUP.md#2-trust-and-test-the-three-storage-servers) once the three storage servers are ready.
