package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type storedItem struct {
	Path     string    `json:"path"`
	Folder   bool      `json:"folder"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	EntryID  int       `json:"entryId,omitempty"`
}

type inventory struct {
	Root   string       `json:"root"`
	Status string       `json:"status"`
	Items  []storedItem `json:"items"`
}

// Inspect the fixed application directory without accepting a client-supplied path.
func (r *remote) inventory() ([]storedItem, error) {
	root := path.Join(r.root, "users")
	items := []storedItem{}
	info, err := r.client.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		return items, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("storage users path is not a directory")
	}
	walk := r.client.Walk(root)
	for walk.Step() {
		if err := walk.Err(); err != nil {
			return nil, err
		}
		info := walk.Stat()
		if walk.Path() == root || (!info.IsDir() && !info.Mode().IsRegular()) ||
			strings.HasSuffix(info.Name(), ".filesync-tmp") {
			continue
		}
		items = append(items, storedItem{
			Path: strings.TrimPrefix(walk.Path(), root+"/"), Folder: info.IsDir(),
			Size: info.Size(), Modified: info.ModTime(),
		})
	}
	return items, nil
}

func (a *app) liveFileIDs(ctx context.Context) (map[string]int, error) {
	rows, err := a.db.Query(ctx, `WITH RECURSIVE tree AS (
		SELECT id, owner_id, folder, owner_id || '/' || name AS relative_path
		FROM entries WHERE parent_id IS NULL AND NOT deleted
		UNION ALL
		SELECT e.id, e.owner_id, e.folder, t.relative_path || '/' || e.name
		FROM entries e JOIN tree t ON e.parent_id=t.id AND e.owner_id=t.owner_id
		WHERE NOT e.deleted
	)
	SELECT relative_path, id FROM tree WHERE NOT folder`)
	if err != nil {
		return nil, err
	}
	fileIDs := make(map[string]int)
	var relativePath string
	var entryID int
	_, err = pgx.ForEachRow(rows, []any{&relativePath, &entryID}, func() error {
		fileIDs[relativePath] = entryID
		return nil
	})
	return fileIDs, err
}

func (a *app) servers(w http.ResponseWriter, r *http.Request, user account) {
	if !user.Admin {
		problem(w, http.StatusForbidden, "Only administrators can inspect storage servers.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	fileIDs, err := a.liveFileIDs(ctx)
	if err != nil {
		a.fail(w, err)
		return
	}
	type result struct {
		role      string
		inventory inventory
	}
	results := make(chan result, len(roles))
	for _, role := range roles {
		go func() {
			n := a.nodes[role]
			data := inventory{Root: path.Join(n.root, "users"), Status: "Offline"}
			defer func() { results <- result{role, data} }()
			files, err := n.connect(ctx, a.key, a.hostKey)
			if err != nil {
				a.logger.Printf("Inspect %s: %v", role, err)
				return
			}
			defer files.close()
			data.Items, err = files.inventory()
			if err != nil {
				a.logger.Printf("List %s: %v", role, err)
				data.Status = "Scan failed"
				return
			}
			if role != "archive" {
				for i := range data.Items {
					item := &data.Items[i]
					if !item.Folder {
						item.EntryID = fileIDs[item.Path]
					}
				}
			}
			data.Status = "Online"
		}()
	}
	servers := make(map[string]inventory)
	for range roles {
		result := <-results
		servers[result.role] = result.inventory
	}
	now := time.Now().UTC()
	reply(w, 200, map[string]any{
		"servers": servers, "checked": now,
		"nextSync": now.Truncate(3 * time.Minute).Add(3 * time.Minute),
	})
}
