package backend

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/DanielHreben/blueslip/internal/testagent"
)

func TestBitwardenKeyName(t *testing.T) {
	a := testagent.Start(t, testagent.Approve)
	b := NewBitwarden(a.Socket)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	name, err := b.KeyName(ctx, ssh.FingerprintSHA256(a.Pub))
	if err != nil || name != "test-key" {
		t.Fatalf("got %q, %v", name, err)
	}
	name, err = b.KeyName(ctx, "SHA256:nope")
	if err != nil || name != "" {
		t.Fatalf("unknown: got %q, %v", name, err)
	}
	if b.Name() != "bitwarden" {
		t.Errorf("name %q", b.Name())
	}
}

func TestBitwardenOwns(t *testing.T) {
	a := testagent.Start(t, testagent.Approve)
	link := filepath.Join(t.TempDir(), "agent.sock")
	if err := os.Symlink(a.Socket, link); err != nil {
		t.Fatal(err)
	}
	b := NewBitwarden(a.Socket)
	if !b.Owns(link) {
		t.Errorf("symlink not owned")
	}
	if b.Owns(filepath.Join(t.TempDir(), "other.sock")) || b.Owns("") {
		t.Errorf("other path owned")
	}
}

func TestBitwardenHealthDeadSocket(t *testing.T) {
	b := NewBitwarden(filepath.Join(t.TempDir(), "dead.sock"))
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := b.Health(ctx); err == nil {
		t.Fatal("no error")
	}
	if time.Since(start) > time.Second {
		t.Errorf("took %s", time.Since(start))
	}
}

func TestBitwardenHealthLists(t *testing.T) {
	a := testagent.Start(t, testagent.Approve)
	keys, err := NewBitwarden(a.Socket).Health(context.Background())
	if err != nil || len(keys) != 1 || keys[0] != "test-key" {
		t.Fatalf("got %v, %v", keys, err)
	}
}
