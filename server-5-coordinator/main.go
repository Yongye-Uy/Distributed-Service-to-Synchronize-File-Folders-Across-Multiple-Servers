package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type app struct {
	db           *pgxpool.Pool
	nodes        map[string]node
	key          ssh.Signer
	hostKey      ssh.HostKeyCallback
	secureCookie bool
	logger       *log.Logger
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if os.Getenv("DATABASE_URL") == "" {
		return errors.New("DATABASE_URL is required")
	}
	db, err := pgxpool.New(startup, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Ping(startup); err != nil {
		return err
	}
	if err := migrate(startup, db); err != nil {
		return err
	}
	privateKey, err := os.ReadFile(env("SSH_PRIVATE_KEY", "storage_key"))
	if err != nil {
		return err
	}
	key, err := ssh.ParsePrivateKey(privateKey)
	if err != nil {
		return err
	}
	hostKey, err := knownhosts.New(env("SSH_KNOWN_HOSTS", "known_hosts"))
	if err != nil {
		return err
	}
	a := &app{db: db, key: key, hostKey: hostKey, secureCookie: env("SECURE_COOKIE", "true") != "false", logger: log.Default()}
	if err := a.configure(startup); err != nil {
		return err
	}
	if len(os.Args) > 1 {
		if len(os.Args) != 2 || os.Args[1] != "sync-pending" {
			return errors.New("usage: coordinator [sync-pending]")
		}
		return a.syncPending(ctx)
	}
	server := &http.Server{
		Addr: env("HTTP_ADDR", "127.0.0.1:8080"), Handler: a.routes(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 45 * time.Second,
		WriteTimeout: 65 * time.Second, IdleTimeout: time.Minute,
	}
	go func() {
		<-ctx.Done()
		shutdown, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		server.Shutdown(shutdown)
	}()
	a.logger.Printf("Coordinator listening at %s", server.Addr)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (a *app) configure(ctx context.Context) error {
	for _, role := range roles {
		prefix := strings.ToUpper(role)
		if addr := os.Getenv(prefix + "_SSH_ADDR"); addr != "" {
			root := env(prefix+"_STORAGE_ROOT", "/var/file-sync")
			if _, _, err := net.SplitHostPort(addr); err != nil || !path.IsAbs(root) || path.Clean(root) == "/" {
				return fmt.Errorf("invalid %s storage address or root", role)
			}
			_, err := a.db.Exec(ctx, `INSERT INTO storage_nodes (role,address,ssh_user,root_path)
				VALUES ($1,$2,$3,$4) ON CONFLICT (role) DO UPDATE SET
				address=excluded.address,ssh_user=excluded.ssh_user,root_path=excluded.root_path`,
				role, addr, env(prefix+"_SSH_USER", "file-sync"), root)
			if err != nil {
				return err
			}
		}
	}
	rows, err := a.db.Query(ctx, `SELECT role,address,ssh_user,root_path FROM storage_nodes`)
	if err != nil {
		return err
	}
	defer rows.Close()
	a.nodes = make(map[string]node)
	for rows.Next() {
		var n node
		if err := rows.Scan(&n.role, &n.address, &n.user, &n.root); err != nil {
			return err
		}
		a.nodes[n.role] = n
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(a.nodes) != len(roles) {
		return errors.New("set MAIN_SSH_ADDR, STANDBY_SSH_ADDR and ARCHIVE_SSH_ADDR")
	}
	var hasAdmin bool
	if err := a.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM accounts WHERE is_admin)`).Scan(&hasAdmin); err != nil {
		return err
	}
	if hasAdmin {
		return nil
	}
	username, password := env("ADMIN_USERNAME", "admin"), os.Getenv("ADMIN_PASSWORD")
	if !validLogin(username, password) || len(password) < 10 {
		return errors.New("set ADMIN_USERNAME and ADMIN_PASSWORD to create the first admin")
	}
	return a.createAccount(ctx, username, username, password, true)
}
