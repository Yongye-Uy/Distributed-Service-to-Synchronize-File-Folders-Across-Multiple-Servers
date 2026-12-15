package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
)

type account struct {
	ID       int               `json:"id"`
	Username string            `json:"username"`
	FullName string            `json:"fullName"`
	Admin    bool              `json:"admin"`
	Pending  bool              `json:"pending"`
	Replicas map[string]string `json:"replicas,omitempty"`
	Counts   map[string]int    `json:"counts,omitempty"`
}

type signedIn func(http.ResponseWriter, *http.Request, account)

const cookieName = "filesync_session"

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		if err := a.db.Ping(r.Context()); err != nil {
			problem(w, 503, "The database is unavailable.")
			return
		}
		reply(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /api/login", a.login)
	mux.HandleFunc("GET /api/me", a.auth(func(w http.ResponseWriter, _ *http.Request, user account) {
		reply(w, 200, user)
	}))
	mux.HandleFunc("POST /api/logout", a.auth(a.logout))
	mux.HandleFunc("GET /api/drives", a.auth(a.drives))
	mux.HandleFunc("GET /api/servers", a.auth(a.servers))
	mux.HandleFunc("POST /api/accounts", a.auth(a.addAccount))
	mux.HandleFunc("GET /api/drives/{owner}/entries", a.drive(false, a.entries))
	mux.HandleFunc("POST /api/drives/{owner}/folders", a.drive(true, a.folder))
	mux.HandleFunc("PUT /api/drives/{owner}/files", a.drive(true, a.upload))
	mux.HandleFunc("DELETE /api/drives/{owner}/files/{id}", a.drive(false, a.delete))
	mux.HandleFunc("GET /api/drives/{owner}/files/{id}", a.drive(false, a.download))
	mux.HandleFunc("GET /api/drives/{owner}/history", a.drive(false, a.history))
	mux.HandleFunc("POST /api/drives/{owner}/files/{id}/restore/{version}", a.drive(false, a.restore))
	mux.HandleFunc("POST /api/drives/{owner}/sync", a.drive(false, a.sync))
	mux.HandleFunc("POST /api/sync", a.auth(a.syncAll))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-FileSync") != "1" {
			problem(w, 403, "The request is missing the app header.")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func problem(w http.ResponseWriter, status int, message string) {
	reply(w, status, map[string]string{"error": message})
}

func (a *app) fail(w http.ResponseWriter, err error) {
	var dbErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		problem(w, 404, "The requested item was not found.")
	case errors.Is(err, errConflict):
		problem(w, 409, err.Error())
	case errors.Is(err, errUnavailable):
		problem(w, 503, err.Error())
	case errors.As(err, &dbErr) && dbErr.Code == "23505":
		problem(w, 409, "That account already exists.")
	default:
		a.logger.Print(err)
		problem(w, 500, "The coordinator could not complete the request.")
	}
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	d.DisallowUnknownFields()
	if d.Decode(target) != nil || d.Decode(new(any)) != io.EOF {
		problem(w, 400, "Invalid request data.")
		return false
	}
	return true
}

func validUsername(username string) bool {
	length := utf8.RuneCountInString(username)
	if length < 3 || length > 32 {
		return false
	}
	first, _ := utf8.DecodeRuneInString(username)
	return (unicode.IsLetter(first) || unicode.IsDigit(first)) &&
		strings.IndexFunc(username, func(r rune) bool {
			return !(unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || strings.ContainsRune(" ._-", r))
		}) == -1
}

func validLogin(username, password string) bool {
	return validUsername(username) && password != "" && len(password) <= 72
}

func validateName(name string) bool {
	return name == strings.TrimSpace(name) && len(name) > 0 && len(name) <= 180 &&
		utf8.ValidString(name) && name != "." && name != ".." && name != ".versions" &&
		!strings.HasSuffix(name, ".filesync-tmp") &&
		!strings.ContainsAny(name, "/\\") && strings.IndexFunc(name, unicode.IsControl) == -1
}

type credentials struct{ Username, Password string }

func (a *app) createAccount(ctx context.Context, username, fullName, password string, admin bool) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = a.db.Exec(ctx, `INSERT INTO accounts (username,full_name,password_hash,is_admin,sync_pending)
		VALUES ($1,$2,$3,$4,true)`, username, fullName, hash, admin)
	return err
}

func (a *app) login(w http.ResponseWriter, r *http.Request) {
	var input credentials
	if !decode(w, r, &input) {
		return
	}
	input.Username = strings.TrimSpace(input.Username)
	if !validLogin(input.Username, input.Password) {
		problem(w, 401, "Invalid username or password.")
		return
	}
	var user account
	var hash []byte
	err := a.db.QueryRow(r.Context(), `SELECT id,username,full_name,is_admin,sync_pending,password_hash
		FROM accounts WHERE lower(username)=lower($1)`, input.Username).
		Scan(&user.ID, &user.Username, &user.FullName, &user.Admin, &user.Pending, &hash)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		a.fail(w, err)
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		hash = []byte("$2a$10$7EqJtq98hPqEX7fNZaFWoO5MJ0Vf4raYezriYdKTmuT4HmO4ipNPW")
	}
	if check := bcrypt.CompareHashAndPassword(hash, []byte(input.Password)); check != nil || err != nil {
		problem(w, 401, "Invalid username or password.")
		return
	}
	token := base64.RawURLEncoding.EncodeToString(randBytes())
	digest := sha256.Sum256([]byte(token))
	expires := time.Now().Add(12 * time.Hour)
	if _, err := a.db.Exec(r.Context(), `INSERT INTO sessions (token_hash,account_id,expires_at) VALUES ($1,$2,$3)`, digest[:], user.ID, expires); err != nil {
		a.fail(w, err)
		return
	}
	a.setCookie(w, token, 43200)
	reply(w, 200, user)
}

func randBytes() []byte {
	bytes := make([]byte, 32)
	rand.Read(bytes)
	return bytes
}

func (a *app) setCookie(w http.ResponseWriter, token string, age int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true,
		Secure: a.secureCookie, SameSite: http.SameSiteStrictMode, MaxAge: age})
}

func (a *app) auth(next signedIn) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(cookieName)
		if err != nil {
			problem(w, 401, "Sign in to continue.")
			return
		}
		digest := sha256.Sum256([]byte(cookie.Value))
		var user account
		err = a.db.QueryRow(r.Context(), `SELECT a.id,a.username,a.full_name,a.is_admin,a.sync_pending
			FROM sessions s JOIN accounts a ON s.account_id=a.id WHERE s.token_hash=$1 AND s.expires_at>now()`, digest[:]).
			Scan(&user.ID, &user.Username, &user.FullName, &user.Admin, &user.Pending)
		if errors.Is(err, pgx.ErrNoRows) {
			problem(w, 401, "Your session has expired. Sign in again.")
			return
		}
		if err != nil {
			a.fail(w, err)
			return
		}
		next(w, r, user)
	}
}

func (a *app) logout(w http.ResponseWriter, r *http.Request, _ account) {
	cookie, _ := r.Cookie(cookieName)
	digest := sha256.Sum256([]byte(cookie.Value))
	if _, err := a.db.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash=$1`, digest[:]); err != nil {
		a.fail(w, err)
		return
	}
	a.setCookie(w, "", -1)
	w.WriteHeader(204)
}

func (a *app) addAccount(w http.ResponseWriter, r *http.Request, user account) {
	if !user.Admin {
		problem(w, 403, "Only an administrator can create accounts.")
		return
	}
	var input struct {
		credentials
		FullName *string `json:"fullName"`
	}
	if !decode(w, r, &input) {
		return
	}
	input.Username = strings.TrimSpace(input.Username)
	if !validUsername(input.Username) {
		problem(w, 400, "Use 3–32 characters starting with a letter or number. Spaces, dots, underscores, and hyphens are allowed.")
		return
	}
	if utf8.RuneCountInString(input.Password) != 8 {
		problem(w, 400, "The password must be exactly 8 characters.")
		return
	}
	fullName := input.Username
	if input.FullName != nil {
		fullName = strings.TrimSpace(*input.FullName)
	}
	if fullName == "" || utf8.RuneCountInString(fullName) > 80 || strings.IndexFunc(fullName, unicode.IsControl) >= 0 {
		problem(w, 400, "Enter a full name of 1–80 characters.")
		return
	}
	if err := a.createAccount(r.Context(), input.Username, fullName, input.Password, false); err != nil {
		a.fail(w, err)
		return
	}
	w.WriteHeader(201)
}

func (a *app) drives(w http.ResponseWriter, r *http.Request, user account) {
	rows, err := a.db.Query(r.Context(), `SELECT id,username,full_name,is_admin,sync_pending,replica_status,replica_counts
		FROM accounts WHERE $1 OR id=$2 ORDER BY lower(username)`, user.Admin, user.ID)
	if err != nil {
		a.fail(w, err)
		return
	}
	drives, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (drive account, err error) {
		err = row.Scan(&drive.ID, &drive.Username, &drive.FullName, &drive.Admin, &drive.Pending, &drive.Replicas, &drive.Counts)
		return
	})
	if err != nil {
		a.fail(w, err)
		return
	}
	reply(w, 200, drives)
}

func (a *app) drive(ownerOnly bool, next func(http.ResponseWriter, *http.Request, int)) http.HandlerFunc {
	return a.auth(func(w http.ResponseWriter, r *http.Request, user account) {
		owner, ok := positive(w, r.PathValue("owner"))
		if !ok {
			return
		}
		if user.ID != owner && (ownerOnly || !user.Admin) {
			problem(w, 403, "You do not have access to this drive action.")
			return
		}
		if user.ID != owner {
			var id int
			if err := a.db.QueryRow(r.Context(), `SELECT id FROM accounts WHERE id=$1`, owner).Scan(&id); err != nil {
				a.fail(w, err)
				return
			}
		}
		next(w, r, owner)
	})
}

func positive(w http.ResponseWriter, value string) (int, bool) {
	id, err := strconv.ParseInt(value, 10, 32)
	if err != nil || id <= 0 {
		problem(w, 400, "Invalid item ID.")
		return 0, false
	}
	return int(id), true
}

func (a *app) entries(w http.ResponseWriter, r *http.Request, owner int) {
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	defer tx.Rollback(context.Background())
	entries, err := listTree(r.Context(), tx, owner)
	if err != nil {
		a.fail(w, err)
		return
	}
	visible := []entry{}
	for _, item := range entries {
		if !item.Deleted {
			visible = append(visible, item)
		}
	}
	reply(w, 200, visible)
}

func (a *app) folder(w http.ResponseWriter, r *http.Request, owner int) {
	var input struct {
		Name   string
		Parent int
	}
	if !decode(w, r, &input) {
		return
	}
	if !validateName(input.Name) || input.Parent < 0 || input.Parent > 2147483647 {
		problem(w, 400, "Enter a valid folder name and parent.")
		return
	}
	id, err := a.save(r.Context(), owner, input.Parent, input.Name, true, nil)
	if err != nil {
		a.fail(w, err)
		return
	}
	a.afterChange(w, r, owner, id)
}

func (a *app) upload(w http.ResponseWriter, r *http.Request, owner int) {
	name := r.URL.Query().Get("name")
	parent, err := strconv.ParseInt(r.URL.Query().Get("parent"), 10, 32)
	if err != nil || parent < 0 || !validateName(name) {
		problem(w, 400, "Enter a valid file name and parent.")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxFile))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			problem(w, 413, "Files are limited to 20 MiB.")
		} else {
			problem(w, 400, "The file could not be read.")
		}
		return
	}
	id, err := a.save(r.Context(), owner, int(parent), name, false, data)
	if err != nil {
		a.fail(w, err)
		return
	}
	a.afterChange(w, r, owner, id)
}

func (a *app) delete(w http.ResponseWriter, r *http.Request, owner int) {
	id, ok := positive(w, r.PathValue("id"))
	if !ok {
		return
	}
	if err := a.deleteFile(r.Context(), owner, id); err != nil {
		a.fail(w, err)
		return
	}
	a.afterChange(w, r, owner, id)
}

func (a *app) download(w http.ResponseWriter, r *http.Request, owner int) {
	id, ok := positive(w, r.PathValue("id"))
	if !ok {
		return
	}
	var number int
	if raw := r.URL.Query().Get("version"); raw != "" {
		number, ok = positive(w, raw)
		if !ok {
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	e, data, err := a.fileVersion(ctx, owner, id, number, false)
	if err != nil {
		a.fail(w, err)
		return
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": e.Name}))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(data)
}

func (a *app) history(w http.ResponseWriter, r *http.Request, owner int) {
	rows, err := a.db.Query(r.Context(), `WITH RECURSIVE tree AS (
		SELECT id,name,deleted,version,''::text AS folder_path FROM entries WHERE owner_id=$1 AND parent_id IS NULL
		UNION ALL
		SELECT e.id,e.name,e.deleted,e.version,concat_ws('/', nullif(t.folder_path,''),t.name)
		FROM entries e JOIN tree t ON e.parent_id=t.id WHERE e.owner_id=$1
	)
	SELECT t.id,t.name,t.deleted,v.number,v.size,v.created_at,t.folder_path,(NOT t.deleted AND t.version=v.number)
	FROM tree t JOIN versions v ON t.id=v.entry_id WHERE v.archived ORDER BY v.created_at DESC,v.entry_id DESC,v.number DESC`, owner)
	if err != nil {
		a.fail(w, err)
		return
	}
	type record struct {
		version
		Name       string `json:"name"`
		Deleted    bool   `json:"deleted"`
		FolderPath string `json:"folder_path"`
		Current    bool   `json:"current"`
	}
	out := []record{}
	defer rows.Close()
	for rows.Next() {
		var v record
		if err := rows.Scan(&v.Entry, &v.Name, &v.Deleted, &v.Number, &v.Size, &v.Created, &v.FolderPath, &v.Current); err != nil {
			a.fail(w, err)
			return
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		a.fail(w, err)
		return
	}
	reply(w, 200, out)
}

func (a *app) restore(w http.ResponseWriter, r *http.Request, owner int) {
	id, ok := positive(w, r.PathValue("id"))
	if !ok {
		return
	}
	number, ok := positive(w, r.PathValue("version"))
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 23*time.Second)
	defer cancel()
	if _, _, err := a.fileVersion(ctx, owner, id, number, true); err != nil {
		a.fail(w, err)
		return
	}
	a.afterChange(w, r, owner, id)
}

func (a *app) afterChange(w http.ResponseWriter, r *http.Request, owner, id int) {
	ctx, cancel := context.WithTimeout(r.Context(), 24*time.Second)
	defer cancel()
	result, err := a.applyChange(ctx, owner, id)
	if err != nil {
		a.logger.Print(err)
		reply(w, 202, syncReport{Replicas: map[string]string{"main": "Pending", "standby": "Pending", "archive": "Pending"}})
		return
	}
	reply(w, 200, result)
}

func (a *app) sync(w http.ResponseWriter, r *http.Request, owner int) {
	ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
	defer cancel()
	if _, err := a.db.Exec(ctx, `UPDATE accounts SET sync_pending=true WHERE id=$1`, owner); err != nil {
		a.fail(w, err)
		return
	}
	result, err := a.syncDrive(ctx, owner)
	if err != nil {
		a.fail(w, err)
		return
	}
	reply(w, 200, result)
}

func (a *app) driveIDs(ctx context.Context, pendingOnly bool) ([]int, error) {
	rows, err := a.db.Query(ctx, `SELECT id FROM accounts WHERE NOT $1 OR sync_pending ORDER BY id`, pendingOnly)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int])
}

func (a *app) syncAll(w http.ResponseWriter, r *http.Request, user account) {
	if !user.Admin {
		problem(w, 403, "Only an administrator can sync all drives.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	_, err := a.db.Exec(ctx, `UPDATE accounts SET sync_pending=true`)
	if err != nil {
		a.fail(w, err)
		return
	}
	reply(w, 202, map[string]string{"message": "All drives are queued for synchronization."})
}
