package backend

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

type bitwarden struct{ socket string }

// NewBitwarden returns the Bitwarden SSH agent back-end. It speaks the plain
// agent protocol, so any agent socket works (tests use one).
func NewBitwarden(socket string) Backend { return bitwarden{socket: socket} }

func (bitwarden) Name() string { return "bitwarden" }

func canon(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

func (b bitwarden) Owns(socket string) bool {
	return socket != "" && canon(socket) == canon(b.socket)
}

func (b bitwarden) list(ctx context.Context) ([]*agent.Key, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", b.socket)
	if err != nil {
		return nil, fmt.Errorf("key agent at %s doesn't answer: %w", b.socket, err)
	}
	defer c.Close()
	if dl, ok := ctx.Deadline(); ok {
		c.SetDeadline(dl)
	} else {
		c.SetDeadline(time.Now().Add(2 * time.Second))
	}
	keys, err := agent.NewClient(c).List()
	if err != nil {
		return nil, fmt.Errorf("key agent at %s: %w", b.socket, err)
	}
	return keys, nil
}

func (b bitwarden) KeyName(ctx context.Context, fingerprint string) (string, error) {
	keys, err := b.list(ctx)
	if err != nil {
		return "", err
	}
	for _, k := range keys {
		if ssh.FingerprintSHA256(k) == fingerprint {
			return k.Comment, nil
		}
	}
	return "", nil
}

func (b bitwarden) Health(ctx context.Context) ([]string, error) {
	keys, err := b.list(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(keys))
	for _, k := range keys {
		names = append(names, k.Comment)
	}
	return names, nil
}
