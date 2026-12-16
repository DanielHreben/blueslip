package backend

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"time"

	"golang.org/x/crypto/ssh/agent"
)

// defaultListTimeout bounds a key listing when the caller sets no deadline.
const defaultListTimeout = 2 * time.Second

// standard is a key agent that speaks the standard SSH agent protocol. Back-ends
// for such agents need only a name and a default socket (decision 0004).
type standard struct{ name, socket string }

// Standard returns a back-end for an agent that speaks the standard protocol.
func Standard(name, socket string) Backend { return standard{name: name, socket: socket} }

func (s standard) Name() string   { return s.name }
func (s standard) Socket() string { return s.socket }

func (s standard) Owns(socket string) bool {
	return socket != "" && canon(socket) == canon(s.socket)
}

func (s standard) Health(ctx context.Context) ([]string, error) {
	keys, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(keys))
	for _, k := range keys {
		names = append(names, k.Comment)
	}
	return names, nil
}

// KeyName is the first readable file's key. A standard back-end never asks its agent,
// which for some agents raises a prompt while locked (decision 0046).
func (standard) KeyName(_ context.Context, files []string) (Key, bool) { return firstFile(files) }

func (s standard) list(ctx context.Context) ([]*agent.Key, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultListTimeout)
		defer cancel()
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", s.socket)
	if err != nil {
		return nil, fmt.Errorf("key agent at %s doesn't answer: %w", s.socket, err)
	}
	// Closing the connection when the context ends stops a listing that hangs.
	stop := context.AfterFunc(ctx, func() { closeQuietly(c) })
	defer stop()
	defer closeQuietly(c)
	keys, err := agent.NewClient(c).List()
	if err != nil {
		return nil, fmt.Errorf("key agent at %s: %w", s.socket, err)
	}
	return keys, nil
}

// closeQuietly closes a read-only connection: a failed close loses nothing.
func closeQuietly(c net.Conn) {
	_ = c.Close() //nolint:errcheck // read-only: a failed close loses nothing
}

func canon(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}
