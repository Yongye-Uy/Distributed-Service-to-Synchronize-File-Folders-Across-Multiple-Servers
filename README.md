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

Open [http://127.0.0.1:8000](http://127.0.0.1:8000). The default local login is **admin** with password **admin-1234**. To choose a different first login, set `ADMIN_USERNAME` and `ADMIN_PASSWORD` in a `.env` beside `compose.yaml` before the first start with an empty database. Compose supplies the local database and SSH settings. The coordinator applies its migrations and creates the first administrator on startup.

On **Users**, administrators can see accounts, open each drive, and view storage totals. Select **Create account** and enter a username such as `User 1`, an eight-character password, and its confirmation. The username identifies the drive and is used to sign in. The web page loads Bootstrap and Bootstrap Icons from jsDelivr.

```sh
docker compose logs -f web coordinator
docker compose down
```

The named volumes retain the database, SSH keys, and stored files when the containers stop.

## Demo checklist

1. Create accounts for two members. Sign in as each and create **Private folder**. Both names are accepted because the folders have separate owners. An admin can select either drive and see its owner in the table.
2. Upload a file. Check that Main holds it immediately and Standby and Archive show **Queued**. Wait for the next scheduled sync and check the copies on all three servers.
3. Delete the file. Verify it disappears from Main and Standby. Download a saved copy from Archive to verify that it remains readable.
4. Upload another file and click **Sync now** before the next scheduled run. Verify the new file reaches Standby and Archive immediately. The first file stays deleted from the live drive.
5. Select **Restore version** on an archive row. The selected version becomes current and the number of archive versions stays the same.

To inspect the physical layout while the local stack is running:

```sh
docker compose exec main find /var/file-sync/users
docker compose exec standby find /var/file-sync/users
docker compose exec archive find /var/file-sync/users
```

Main and standby keep the current file at `users/<owner-id>/<folder>/<filename>`. Archive versions use `users/<owner-id>/<folder>/.versions/<file-id>/<version>/<filename>`. For an outage demo, run `docker compose stop standby`, upload a file and click **Sync now**. Run `docker compose start standby` and let the next scheduled sync retry the pending upload.

### Three-minute schedule

The coordinator syncs drives with queued changes every third minute on the clock, for example 10:00, 10:03, and 10:06. **Sync now** runs replication immediately for the selected drive. Check scheduled sync output with this command.

```sh
docker compose logs -f coordinator
```

Folder creation creates directories on all three servers immediately. File uploads and text files go to Main first. The database retains pending bytes so that replacing or deleting an upload before the scheduled sync still preserves each version for Archive. Standby receives only the current live file. Use **Archive → Restore** to bring a deleted file back.

### Compare the three servers as an administrator

Open **Servers** to inspect the storage directories directly over SFTP. Open a username folder to reveal **Sync now** for that owner. Open a folder in any column to compare the same location across all three servers. Select a file to see its physical path and saved versions. **Refresh** only reads the directories. The page also refreshes every 10 seconds while visible and shows the next scheduled sync time.

For a live demo, upload a file just after a scheduled run, then open **Servers**. Point out the Main copy, wait for the next sync, and check the Standby and Archive paths. Repeat with a second upload and use **Sync now** to demonstrate immediate replication. Archive stores each version under `.versions/<file-id>/<version>/`. The explorer groups these versions under the original filename and counts user-visible folders.

## Deploy the homework demo on AWS

Use public IPv4 addresses between servers. The web guide uses Apache2 over HTTP, so restrict access to your test computer and use test credentials and sample files.

1. Start with [Step 1 of the API guide](NOTE/API_SERVER_SETUP.md) to create the SSH key.
2. Follow the [storage guide](NOTE/STORAGE_SERVER_SETUP.md) on each storage server and the [database guide](NOTE/DATABASE_SERVER_SETUP.md) on Server #6.
3. Finish the [API guide](NOTE/API_SERVER_SETUP.md#2-connect-once-to-each-storage-server), then follow the [web guide](NOTE/WEBSITE_SERVER_SETUP.md).

## Behavior and scope

- Members can create folders, manage files, and restore individual versions in their own drive. Administrators can browse all drives, create accounts, and sync a selected drive. From **Servers → Archive #4**, an administrator can select **Restore** beside a file, choose a version, and confirm the original owner's folder as the destination on Main and Standby.
- Uploading the same name in the same folder creates a new version. Folder names are unique per parent and owner.
- Storage counts come from the last successful inventory of each server over SFTP. On Drive they cover the current owner. On the admin Users page they cover all drives. Main and standby count files. Archive counts individual saved versions.
- The upload limit is 20 MiB per file. PostgreSQL temporarily holds upload bytes until the required copies are in place. Sync retries are idempotent and use SHA-256 checksums to identify valid copies.
- A download tries verified copies through the coordinator. Standby can serve reads when main is unavailable. Pending changes stay queued across coordinator restarts.
