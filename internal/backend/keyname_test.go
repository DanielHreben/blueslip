package backend

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

const fileMode = 0o600

// newPub makes a fresh ed25519 public key.
func newPub(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// writePub writes key to path in authorized_keys form, with comment (none if empty).
func writePub(t *testing.T, path string, key ssh.PublicKey, comment string) {
	t.Helper()
	line := ssh.MarshalAuthorizedKey(key)
	if comment != "" {
		line = append(line[:len(line)-1], []byte(" "+comment+"\n")...)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, line, fileMode); err != nil {
		t.Fatal(err)
	}
}

func TestFromFile(t *testing.T) {
	dir := t.TempDir()
	key := newPub(t)
	named := filepath.Join(dir, "work.pub")
	writePub(t, named, key, "deploy key")
	bare := filepath.Join(dir, "bare.pub")
	writePub(t, bare, key, "")
	junk := filepath.Join(dir, "junk.pub")
	if err := os.WriteFile(junk, []byte("not a key\n"), fileMode); err != nil {
		t.Fatal(err)
	}
	fp := ssh.FingerprintSHA256(key)
	cases := []struct {
		path string
		want Key
		ok   bool
	}{
		{named, Key{Name: "deploy key", Fingerprint: fp}, true},
		{bare, Key{Name: "bare", Fingerprint: fp}, true},
		{junk, Key{}, false},
		{filepath.Join(dir, "missing.pub"), Key{}, false},
	}
	for _, c := range cases {
		if got, ok := FromFile(c.path); got != c.want || ok != c.ok {
			t.Errorf("%s: got %+v, %v; want %+v, %v", filepath.Base(c.path), got, ok, c.want, c.ok)
		}
	}
}

func TestStandardKeyNameTriesFilesInOrder(t *testing.T) {
	dir := t.TempDir()
	key := newPub(t)
	second := filepath.Join(dir, "second.pub")
	writePub(t, second, key, "the key")
	s := Standard("x", filepath.Join(dir, "no-agent.sock"))
	got, ok := s.KeyName(t.Context(), []string{filepath.Join(dir, "first"), second})
	if !ok || got != (Key{Name: "the key", Fingerprint: ssh.FingerprintSHA256(key)}) {
		t.Fatalf("got %+v, %v", got, ok)
	}
}

func TestStandardKeyNameNeverAsksTheAgent(t *testing.T) {
	// The agent answers but never replies: asking it would hang until the deadline.
	sock := listen(t, func(net.Conn) { <-make(chan struct{}) })
	s := Standard("x", sock)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	start := time.Now()
	if got, ok := s.KeyName(ctx, []string{"/nonexistent/key.pub"}); ok || got != (Key{}) {
		t.Fatalf("got %+v, %v", got, ok)
	}
	if time.Since(start) > 200*time.Millisecond {
		t.Errorf("took %s: it asked the agent", time.Since(start))
	}
}
