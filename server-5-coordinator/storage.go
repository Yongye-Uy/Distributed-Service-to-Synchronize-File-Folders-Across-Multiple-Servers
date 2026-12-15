package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const maxFile = 20 << 20

var roles = []string{"main", "standby", "archive"}

type node struct {
	role, address, user, root string
}

type remote struct {
	client *sftp.Client
	ssh    *ssh.Client
	stop   func() bool
	root   string
}

func (n node) connect(ctx context.Context, key ssh.Signer, hostKey ssh.HostKeyCallback) (*remote, error) {
	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", n.address)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	conn.SetDeadline(time.Now().Add(8 * time.Second))
	config := &ssh.ClientConfig{
		User: n.user, Auth: []ssh.AuthMethod{ssh.PublicKeys(key)}, HostKeyCallback: hostKey,
	}
	transport, chans, reqs, err := ssh.NewClientConn(conn, n.address, config)
	if err != nil {
		stop()
		conn.Close()
		return nil, err
	}
	client := ssh.NewClient(transport, chans, reqs)
	files, err := sftp.NewClient(client)
	if err != nil {
		stop()
		client.Close()
		return nil, err
	}
	conn.SetDeadline(time.Time{})
	return &remote{files, client, stop, n.root}, nil
}

func (r *remote) close() {
	r.stop()
	r.ssh.Close()
	r.client.Close()
}

func (r *remote) mkdir(relative string) error {
	return r.client.MkdirAll(path.Join(r.root, relative))
}

func (r *remote) countFiles(relative string) (int, error) {
	count := 0
	walk := r.client.Walk(path.Join(r.root, relative))
	for walk.Step() {
		if err := walk.Err(); err != nil {
			return 0, err
		}
		info := walk.Stat()
		if info.Mode().IsRegular() && !strings.HasSuffix(info.Name(), ".filesync-tmp") {
			count++
		}
	}
	return count, nil
}

func (r *remote) remove(relative string) error {
	err := r.client.Remove(path.Join(r.root, relative))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (r *remote) matches(relative string, digest []byte) (bool, error) {
	f, err := r.client.Open(path.Join(r.root, relative))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, io.LimitReader(f, maxFile+1)); err != nil {
		return false, err
	}
	return bytes.Equal(hash.Sum(nil), digest), nil
}

func (r *remote) read(relative string, digest []byte) ([]byte, error) {
	f, err := r.client.Open(path.Join(r.root, relative))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(data)
	if len(data) > maxFile || !bytes.Equal(hash[:], digest) {
		return nil, fmt.Errorf("file checksum mismatch")
	}
	return data, nil
}

func (r *remote) write(relative string, data []byte) error {
	if err := r.mkdir(path.Dir(relative)); err != nil {
		return err
	}
	final := path.Join(r.root, relative)
	// This suffix is reserved by validateName. The drive lock serializes retries.
	temp := final + ".filesync-tmp"
	f, err := r.client.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	return r.client.PosixRename(temp, final)
}
