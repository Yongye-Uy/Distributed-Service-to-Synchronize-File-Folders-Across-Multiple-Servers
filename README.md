# Mission 2 · Distributed File Sync

The Go web app serves Bootstrap HTML, CSS, and vanilla JavaScript and forwards API requests to a separate Go coordinator. The coordinator uses PostgreSQL for accounts, drive metadata, version history, and pending replication. It uses SFTP over SSH for storage operations.

| Server | Role | Runs on the server |
| --- | --- | --- |
| 1 | Web app | Go web binary with embedded static assets |
| 2 | Main storage | OpenSSH and an application storage directory |
| 3 | Standby storage | OpenSSH and an application storage directory |
| 4 | Archive storage | OpenSSH and an application storage directory |
| 5 | Coordinator | Go API binary with embedded SQL migrations |
| 6 | Database | PostgreSQL 15 or later |

## Run locally with Docker

From the project root, start the six services. Compose also runs a one-time fixture to create local SSH keys.

```sh
docker compose up --build -d --wait
```

Open [http://127.0.0.1:8000](http://127.0.0.1:8000). The default local login is **admin** with password **admin-1234**. Set `ADMIN_USERNAME` and `ADMIN_PASSWORD` in the shell before starting with an empty database to change the initial login. The coordinator applies its migrations and seeds the first administrator on startup.

On **Users**, administrators can see accounts, open each drive, and view storage totals. Select **Create account** and enter a username such as `User 1`, an eight-character password, and its confirmation. The username identifies the drive and is used to sign in. The web page loads Bootstrap and Bootstrap Icons from jsDelivr.

```sh
docker compose logs -f web coordinator
docker compose down
```

The named volumes retain the database, SSH keys, and stored files when the containers stop.

## Demo checklist

1. Create accounts for two members. Sign in as each and create **Private folder**. Both names are accepted because the folders have separate owners. An admin can select either drive and see its owner in the table.
2. Upload a file. Check that Main holds it immediately and Standby and Archive show **Queued**. Wait for the next cron run and check the copies on all three servers.
3. Delete the file. Verify it disappears from Main and Standby. Download a saved copy from Archive to verify that it remains readable.
4. Upload another file and click **Sync now** before the next scheduled run. Verify the new file reaches Standby and Archive immediately. The first file stays deleted from the live drive.
5. Select **Restore version** on an archive row. The selected version becomes current and the number of archive versions stays the same.

To inspect the physical layout while the local stack is running:

```sh
docker compose exec main find /var/file-sync/users
docker compose exec standby find /var/file-sync/users
docker compose exec archive find /var/file-sync/users
```

Main and standby keep the current file at `users/<owner-id>/<folder>/<filename>`. Archive versions use `users/<owner-id>/<folder>/.versions/<file-id>/<version>/<filename>`. For an outage demo, run `docker compose stop standby`, upload a file and click **Sync now**. Run `docker compose start standby` and let the next cron job retry the pending upload.

### Three-minute schedule

The local coordinator container starts BusyBox crond. Every third minute on the clock (for example 10:00, 10:03, 10:06), it runs `coordinator sync-pending` for drives with queued changes. **Sync now** runs the same replication logic immediately for the selected drive. The next scheduled time stays on the clock. Check the installed job and its output with these commands.

```sh
docker compose exec coordinator crontab -l
docker compose logs -f coordinator
```

Folder creation still creates directories on all three servers immediately. File uploads and text files go to Main first. The database retains pending bytes so that replacing or deleting an upload before cron runs still preserves each version for Archive. Standby receives only the current live file. Use **Archive → Restore** to bring a deleted file back.

### Compare the three servers as an administrator

Open **Servers** to inspect the storage directories directly over SFTP. Open a username folder to reveal **Sync now** for that owner. Open a folder in any column to compare the same location across all three servers. Select a file to see its physical path and saved versions. **Refresh** only reads the directories. The page also refreshes every 10 seconds while visible and shows the next scheduled cron time.

For a live demo, upload a file just after a scheduled run, then open **Servers**. Point out the Main copy, wait for cron, and check the Standby and Archive paths. Repeat with a second upload and use **Sync now** to demonstrate immediate replication. Archive stores each version under `.versions/<file-id>/<version>/`. The explorer groups these versions under the original filename and counts user-visible folders.

## Deploy on AWS without Docker

Put the instances in one region and use their private addresses for app-to-app traffic. The public entry point is Server #1 over HTTPS. Allow access to the coordinator API on TCP 8080 from Server #1, to storage SSH on TCP 22 from Server #5, and to PostgreSQL on TCP 5432 from Server #5. For Lightsail, apply private network rules through the instances' operating-system firewalls.

### Server 6 · PostgreSQL

Create a dedicated login and an empty database owned by that login. Run the following in `psql` as a PostgreSQL administrator. The password prompt avoids putting the password into SQL history.

```sql
CREATE ROLE filesync LOGIN;
\password filesync
CREATE DATABASE filesync OWNER filesync;
```

Listen on the database's private interface and allow the coordinator's private address for this database and login in `pg_hba.conf`. The coordinator applies the [embedded migrations](server-5-coordinator/migrations) using its database login, which needs permission to create tables.

### Servers 2–4 · OpenSSH storage

On each Ubuntu storage instance, set up a dedicated account and storage directory:

```sh
sudo apt update
sudo apt install -y openssh-server
sudo adduser --disabled-password --gecos "" file-sync
sudo install -d -m 750 -o file-sync -g file-sync /var/file-sync
sudo install -d -m 700 -o file-sync -g file-sync /home/file-sync/.ssh
sudo systemctl enable --now ssh
```

Generate a fresh application key on Server #5 as the Linux user that will run the coordinator:

```sh
install -d -m 700 "$HOME/.ssh"
ssh-keygen -t ed25519 -f "$HOME/.ssh/filesync_storage" -C filesync-coordinator -N ""
```

On each storage server, add the coordinator's **public** key as an `authorized_keys` line prefixed with `restrict,command="internal-sftp" `. Set the file's owner to `file-sync:file-sync` and its mode to `600`. Keep the coordinator's private key on #5.

Read each storage server's `/etc/ssh/ssh_host_ed25519_key.pub` through its authenticated admin session. On #5, put the verified keys in `$HOME/.ssh/filesync_known_hosts`, one line per server. Prefix each key with that server's private IP, or with `[host]:port` for a nondefault SSH port. The coordinator checks these host keys on every connection.

### Server 5 · Coordinator

From `server-5-coordinator`, build with Go 1.25 or later and configure the service environment for its Linux account:

```sh
go build -o coordinator .
export HTTP_ADDR='COORDINATOR_PRIVATE_IP:8080'
export DATABASE_URL='postgres://filesync:ENCODED_PASSWORD@DATABASE_PRIVATE_IP:5432/filesync?sslmode=verify-full'
export SSH_PRIVATE_KEY="$HOME/.ssh/filesync_storage"
export SSH_KNOWN_HOSTS="$HOME/.ssh/filesync_known_hosts"
export MAIN_SSH_ADDR='MAIN_PRIVATE_IP:22'
export STANDBY_SSH_ADDR='STANDBY_PRIVATE_IP:22'
export ARCHIVE_SSH_ADDR='ARCHIVE_PRIVATE_IP:22'
export ADMIN_USERNAME='admin'
read -r -s -p 'Initial admin password: ' ADMIN_PASSWORD
export ADMIN_PASSWORD
./coordinator
```

Replace the private IP placeholders. For `verify-full`, use a database hostname or IP that matches its certificate and configure `sslrootcert` in the URL if needed. URL-encode the database password. The default SSH username is `file-sync` and the default root is `/var/file-sync`. Set `MAIN_SSH_USER`, `STANDBY_SSH_USER`, or `ARCHIVE_SSH_USER` to use different accounts, and the corresponding `*_STORAGE_ROOT` to use different directories.

### Server 5 · Install the cron job

Install and enable cron on Ubuntu. Run the job under the same Linux account as the coordinator. Save the database and SSH exports from the previous section in `$HOME/.config/filesync/cron.env` with mode `600`. Use absolute paths for SSH files. The existing database contains the storage addresses and administrator account.

```sh
sudo apt install -y cron
sudo systemctl enable --now cron
mkdir -p "$HOME/.config/filesync" "$HOME/bin"
install -m 755 ./coordinator "$HOME/bin/coordinator"
touch "$HOME/.config/filesync/cron.env"
chmod 600 "$HOME/.config/filesync/cron.env"
nano "$HOME/.config/filesync/cron.env"
crontab -e
```

Add this line to that account's crontab. The lock skips overlapping scheduled runs.

```cron
*/3 * * * * . "$HOME/.config/filesync/cron.env" && flock -n "$HOME/.config/filesync/sync.lock" "$HOME/bin/coordinator" sync-pending >> "$HOME/.config/filesync/sync.log" 2>&1
```

Check the schedule with `crontab -l` and review `$HOME/.config/filesync/sync.log` after the next scheduled minute.

### Server 1 · Go web app

From `server-1-web`:

```sh
go build -o web .
export COORDINATOR_URL='http://COORDINATOR_PRIVATE_IP:8080'
export HTTP_ADDR='127.0.0.1:8000'
./web
```

Set up your HTTPS reverse proxy on Server #1 to forward to `127.0.0.1:8000`. Session cookies require HTTPS by default. For a persistent deployment, run both Go binaries as supervised services under their respective Linux service accounts.

## Behavior and scope

- Members can create folders, manage files, and restore individual versions in their own drive. Administrators can browse all drives, create accounts, and sync a selected drive. From **Servers → Archive #4**, an administrator can select **Restore** beside a file, choose a version, and confirm the original owner's folder as the destination on Main and Standby.
- Uploading the same name in the same folder creates a new version. Folder names are unique per parent and owner.
- Storage counts come from the last successful inventory of each server over SFTP. On Drive they cover the current owner. On the admin Users page they cover all drives. Main and standby count files. Archive counts individual saved versions.
- The upload limit is 20 MiB per file. PostgreSQL temporarily holds upload bytes until the required copies are in place. Sync retries are idempotent and use SHA-256 checksums to identify valid copies.
- A download tries verified copies through the coordinator. Standby can serve reads when main is unavailable. Pending changes stay queued across coordinator restarts.
