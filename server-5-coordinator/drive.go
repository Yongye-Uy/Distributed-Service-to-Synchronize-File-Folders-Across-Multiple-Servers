package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"path"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

var errConflict = errors.New("A folder or file already uses that name.")
var errUnavailable = errors.New("No storage server has a verified copy of this version.")

type entry struct {
	ID      int       `json:"id"`
	Parent  int       `json:"parent"`
	Name    string    `json:"name"`
	Folder  bool      `json:"folder"`
	Deleted bool      `json:"deleted"`
	Version int       `json:"version"`
	Updated time.Time `json:"updated"`
	Size    int       `json:"size"`
	rel     string
}

type version struct {
	Entry   int       `json:"entry"`
	Number  int       `json:"number"`
	Size    int       `json:"size"`
	Created time.Time `json:"created"`
	digest  []byte
	pending bool
}

const treeSQL = `WITH RECURSIVE tree AS (
	SELECT e.*, 'users/' || owner_id || '/' || name AS rel FROM entries e
	WHERE owner_id=$1 AND parent_id IS NULL
	UNION ALL
	SELECT e.*, t.rel || '/' || e.name FROM entries e JOIN tree t ON e.parent_id=t.id
	WHERE e.owner_id=$1
)
SELECT t.id, coalesce(t.parent_id,0), t.name, t.folder, t.deleted, t.version,
	t.updated_at, coalesce(v.size,0), t.rel
FROM tree t LEFT JOIN versions v ON v.entry_id=t.id AND v.number=t.version `

func scanEntry(row pgx.Row) (e entry, err error) {
	err = row.Scan(&e.ID, &e.Parent, &e.Name, &e.Folder, &e.Deleted, &e.Version, &e.Updated, &e.Size, &e.rel)
	return
}

func listTree(ctx context.Context, tx pgx.Tx, owner int) ([]entry, error) {
	rows, err := tx.Query(ctx, treeSQL+`ORDER BY t.folder DESC,t.rel`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []entry{}
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, e)
	}
	return items, rows.Err()
}

func lockDrive(ctx context.Context, tx pgx.Tx, owner int) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(49502,$1)`, owner)
	return err
}

func markPending(ctx context.Context, tx pgx.Tx, owner int) error {
	_, err := tx.Exec(ctx, `UPDATE accounts SET sync_pending=true WHERE id=$1`, owner)
	return err
}

func (a *app) save(ctx context.Context, owner, parent int, name string, folder bool, data []byte) (int, error) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(context.Background())
	if err := lockDrive(ctx, tx, owner); err != nil {
		return 0, err
	}
	if parent != 0 {
		var id int
		err := tx.QueryRow(ctx, `SELECT id FROM entries WHERE id=$1 AND owner_id=$2 AND folder AND NOT deleted`, parent, owner).Scan(&id)
		if err != nil {
			return 0, err
		}
	}
	var id, number int
	err = tx.QueryRow(ctx, `INSERT INTO entries (owner_id,parent_id,name,folder,version)
		VALUES ($1,nullif($2,0),$3,$4,CASE WHEN $4 THEN 0 ELSE 1 END)
		ON CONFLICT (owner_id,parent_id,name) DO UPDATE
		SET version=(SELECT max(number)+1 FROM versions WHERE entry_id=entries.id),
			deleted=false,updated_at=now()
		WHERE NOT entries.folder AND NOT excluded.folder
		RETURNING id,version`, owner, parent, name, folder).Scan(&id, &number)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, errConflict
	}
	if err != nil {
		return 0, err
	}
	if !folder {
		if err := insertVersion(ctx, tx, id, number, data); err != nil {
			return 0, err
		}
	}
	if err := markPending(ctx, tx, owner); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

func insertVersion(ctx context.Context, tx pgx.Tx, id, number int, data []byte) error {
	digest := sha256.Sum256(data)
	_, err := tx.Exec(ctx, `INSERT INTO versions (entry_id,number,size,digest,pending_data) VALUES ($1,$2,$3,$4,$5)`,
		id, number, len(data), digest[:], data)
	return err
}

func (a *app) deleteFile(ctx context.Context, owner, id int) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if err := lockDrive(ctx, tx, owner); err != nil {
		return err
	}
	var removed int
	err = tx.QueryRow(ctx, `UPDATE entries SET deleted=true,updated_at=now()
		WHERE owner_id=$1 AND id=$2 AND NOT folder RETURNING id`, owner, id).Scan(&removed)
	if err != nil {
		return err
	}
	if err := markPending(ctx, tx, owner); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func archivePath(e entry, number int) string {
	return path.Join(path.Dir(e.rel), ".versions", strconv.Itoa(e.ID), strconv.Itoa(number), e.Name)
}

func driveRoot(owner int) string { return "users/" + strconv.Itoa(owner) }

type replicas struct {
	nodes  map[string]*remote
	status map[string]string
}

func (a *app) openReplicas(ctx context.Context, wanted ...string) *replicas {
	result := &replicas{nodes: map[string]*remote{}, status: map[string]string{}}
	type connection struct {
		role string
		file *remote
		err  error
	}
	results := make(chan connection, len(wanted))
	for _, role := range wanted {
		go func() {
			files, err := a.nodes[role].connect(ctx, a.key, a.hostKey)
			results <- connection{role, files, err}
		}()
	}
	for range wanted {
		resultItem := <-results
		if resultItem.err != nil {
			a.logger.Printf("%s storage: %v", resultItem.role, resultItem.err)
			result.status[resultItem.role] = "Offline"
			continue
		}
		result.nodes[resultItem.role] = resultItem.file
		result.status[resultItem.role] = "Up to date"
	}
	return result
}

func (r *replicas) close() {
	for _, files := range r.nodes {
		files.close()
	}
}

func (r *replicas) record(role string, err error) {
	if err != nil {
		r.status[role] = "Pending"
	}
}

func getVersion(ctx context.Context, tx pgx.Tx, id, number int) (version, error) {
	var v version
	err := tx.QueryRow(ctx, `SELECT entry_id,number,digest,size,created_at,pending_data IS NOT NULL
		FROM versions WHERE entry_id=$1 AND number=$2`, id, number).
		Scan(&v.Entry, &v.Number, &v.digest, &v.Size, &v.Created, &v.pending)
	return v, err
}

func (r *replicas) recover(ctx context.Context, tx pgx.Tx, e entry, v version, archiveFirst bool) ([]byte, error) {
	if archive := r.nodes["archive"]; archiveFirst && archive != nil {
		if data, err := archive.read(archivePath(e, v.Number), v.digest); err == nil {
			return data, nil
		}
	}
	if v.pending {
		var data []byte
		err := tx.QueryRow(ctx, `SELECT pending_data FROM versions WHERE entry_id=$1 AND number=$2`, e.ID, v.Number).Scan(&data)
		if err != nil {
			return nil, err
		}
		if data != nil {
			return data, nil
		}
	}
	for _, role := range []string{"main", "standby", "archive"} {
		files := r.nodes[role]
		if files == nil {
			continue
		}
		target := e.rel
		if role == "archive" {
			target = archivePath(e, v.Number)
		}
		if data, err := files.read(target, v.digest); err == nil {
			return data, nil
		}
	}
	return nil, errUnavailable
}

type syncReport struct {
	Replicas map[string]string `json:"replicas"`
	Counts   map[string]int    `json:"counts,omitempty"`
}

// Apply only the changed entry. A folder creation, delete or restore must never
// flush other uploads that are waiting for the next scheduled sync.
func (a *app) applyChange(ctx context.Context, owner, id int) (*syncReport, error) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background())
	if err := lockDrive(ctx, tx, owner); err != nil {
		return nil, err
	}
	e, err := scanEntry(tx.QueryRow(ctx, treeSQL+`WHERE t.id=$2`, owner, id))
	if err != nil {
		return nil, err
	}
	var previous map[string]string
	if err := tx.QueryRow(ctx, `SELECT replica_status FROM accounts WHERE id=$1`, owner).Scan(&previous); err != nil {
		return nil, err
	}
	wanted := roles
	if e.Deleted {
		wanted = []string{"main", "standby"}
	} else if !e.Folder {
		var archived bool
		if err := tx.QueryRow(ctx, `SELECT archived FROM versions WHERE entry_id=$1 AND number=$2`, e.ID, e.Version).Scan(&archived); err != nil {
			return nil, err
		}
		if !archived {
			wanted = []string{"main"}
			previous["standby"] = "Queued"
			previous["archive"] = "Queued"
		}
	}
	r := a.openReplicas(ctx, wanted...)
	defer r.close()
	if e.Folder || e.Deleted {
		if err := r.syncEntry(ctx, tx, e); err != nil {
			return nil, err
		}
	} else {
		v, err := getVersion(ctx, tx, e.ID, e.Version)
		if err != nil {
			return nil, err
		}
		if err := r.syncVersion(ctx, tx, e, v); err != nil {
			return nil, err
		}
	}
	for role, status := range previous {
		if r.status[role] == "" || (r.status[role] == "Up to date" && status != "Up to date") {
			r.status[role] = status
		}
	}
	var queued bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM versions v JOIN entries e ON e.id=v.entry_id
        WHERE e.owner_id=$1 AND NOT v.archived)`, owner).Scan(&queued); err != nil {
		return nil, err
	}
	if queued {
		r.status["standby"] = "Queued"
		r.status["archive"] = "Queued"
	}
	return r.finish(ctx, tx, owner)
}

func (a *app) syncDrive(ctx context.Context, owner int) (*syncReport, error) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background())
	if err := lockDrive(ctx, tx, owner); err != nil {
		return nil, err
	}
	entries, err := listTree(ctx, tx, owner)
	if err != nil {
		return nil, err
	}
	replicas := a.openReplicas(ctx, roles...)
	defer replicas.close()
	for role, files := range replicas.nodes {
		replicas.record(role, files.mkdir(driveRoot(owner)))
	}
	for _, e := range entries {
		if err := replicas.syncEntry(ctx, tx, e); err != nil {
			return nil, err
		}
	}
	return replicas.finish(ctx, tx, owner)
}

func (replicas *replicas) finish(ctx context.Context, tx pgx.Tx, owner int) (*syncReport, error) {
	counts := make(map[string]int)
	for role, files := range replicas.nodes {
		count, err := files.countFiles(driveRoot(owner))
		replicas.record(role, err)
		if err == nil {
			counts[role] = count
		}
	}
	pending := false
	for _, status := range replicas.status {
		pending = pending || status != "Up to date"
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts SET sync_pending=$2,replica_status=$3,
		replica_counts=replica_counts || $4::jsonb WHERE id=$1`, owner, pending, replicas.status, counts); err != nil {
		return nil, err
	}
	return &syncReport{Replicas: replicas.status, Counts: counts}, tx.Commit(ctx)
}

func (r *replicas) syncEntry(ctx context.Context, tx pgx.Tx, e entry) error {
	if e.Folder {
		for role, remote := range r.nodes {
			r.record(role, remote.mkdir(e.rel))
		}
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT entry_id,number,digest,size,created_at,pending_data IS NOT NULL
		FROM versions WHERE entry_id=$1 ORDER BY number`, e.ID)
	if err != nil {
		return err
	}
	versions, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (v version, err error) {
		err = row.Scan(&v.Entry, &v.Number, &v.digest, &v.Size, &v.Created, &v.pending)
		return
	})
	if err != nil {
		return err
	}
	for _, v := range versions {
		if err := r.syncVersion(ctx, tx, e, v); err != nil {
			return err
		}
	}
	if e.Deleted {
		for _, role := range []string{"main", "standby"} {
			if files := r.nodes[role]; files != nil {
				r.record(role, files.remove(e.rel))
			}
		}
	}
	return nil
}

func (r *replicas) syncVersion(ctx context.Context, tx pgx.Tx, e entry, v version) error {
	var data []byte
	var sourceErr error
	sourceRead := false
	complete := true
	active := !e.Deleted && e.Version == v.Number
	for _, role := range []string{"archive", "main", "standby"} {
		target := e.rel
		if role == "archive" {
			target = archivePath(e, v.Number)
		} else if !active {
			continue
		}
		files := r.nodes[role]
		if files == nil {
			complete = false
			continue
		}
		ok, err := files.matches(target, v.digest)
		if err == nil && !ok {
			if !sourceRead {
				data, sourceErr = r.recover(ctx, tx, e, v, false)
				sourceRead = true
			}
			err = sourceErr
			if err == nil {
				err = files.write(target, data)
			}
		}
		if role == "archive" && err == nil && v.pending {
			if _, dbErr := tx.Exec(ctx, `UPDATE versions SET archived=true WHERE entry_id=$1 AND number=$2 AND NOT archived`, e.ID, v.Number); dbErr != nil {
				return dbErr
			}
		}
		if err != nil {
			complete = false
			r.record(role, err)
		}
	}
	if complete && v.pending {
		_, err := tx.Exec(ctx, `UPDATE versions SET pending_data=NULL WHERE entry_id=$1 AND number=$2`, e.ID, v.Number)
		return err
	}
	return nil
}

func (a *app) fileVersion(ctx context.Context, owner, id, number int, restore bool) (entry, []byte, error) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return entry{}, nil, err
	}
	defer tx.Rollback(context.Background())
	if err := lockDrive(ctx, tx, owner); err != nil {
		return entry{}, nil, err
	}
	e, err := scanEntry(tx.QueryRow(ctx, treeSQL+`WHERE t.id=$2 AND NOT t.folder`, owner, id))
	if err != nil {
		return e, nil, err
	}
	if number == 0 {
		if e.Deleted {
			return e, nil, pgx.ErrNoRows
		}
		number = e.Version
	}
	if restore {
		var archived bool
		if err := tx.QueryRow(ctx, `SELECT archived FROM versions WHERE entry_id=$1 AND number=$2`, id, number).Scan(&archived); err != nil {
			return e, nil, err
		}
		if !archived {
			return e, nil, pgx.ErrNoRows
		}
	}
	v, err := getVersion(ctx, tx, id, number)
	if err != nil {
		return e, nil, err
	}
	r := a.openReplicas(ctx, roles...)
	defer r.close()
	data, err := r.recover(ctx, tx, e, v, restore)
	if err != nil || !restore {
		return e, data, err
	}
	if _, err := tx.Exec(ctx, `UPDATE entries SET version=$2,deleted=false,updated_at=now() WHERE id=$1`, id, number); err != nil {
		return e, nil, err
	}
	if err := markPending(ctx, tx, owner); err != nil {
		return e, nil, err
	}
	return e, nil, tx.Commit(ctx)
}

func nextSync(now time.Time) time.Time {
	const interval = 3 * time.Minute
	return now.Truncate(interval).Add(interval)
}

func (a *app) scheduleSync(ctx context.Context) {
	for {
		timer := time.NewTimer(time.Until(nextSync(time.Now())))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if err := a.syncPending(ctx); err != nil && ctx.Err() == nil {
			a.logger.Printf("Scheduled sync: %v", err)
		}
	}
}

func (a *app) syncPending(ctx context.Context) error {
	ids, err := a.driveIDs(ctx, true)
	if err != nil {
		return err
	}
	a.logger.Printf("Sync: %d pending drives", len(ids))
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		timeout, cancel := context.WithTimeout(ctx, 2*time.Minute)
		report, err := a.syncDrive(timeout, id)
		cancel()
		if err != nil {
			a.logger.Printf("Sync drive %d: %v", id, err)
			continue
		}
		a.logger.Printf("Sync drive %d: %v", id, report.Replicas)
	}
	return nil
}
