package backend

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DanielHreben/blueslip/internal/testagent"
)

const (
	bitwardenName = "bitwarden"
	testKeyName   = "test-key"
)

func TestStandardNameAndSocket(t *testing.T) {
	b := Standard("kind", "/run/agent.sock")
	if b.Name() != "kind" || b.Socket() != "/run/agent.sock" {
		t.Fatalf("got %q at %q", b.Name(), b.Socket())
	}
}

func TestStandardOwns(t *testing.T) {
	a := testagent.Start(t, testagent.Approve)
	link := filepath.Join(t.TempDir(), "agent.sock")
	if err := os.Symlink(a.Socket, link); err != nil {
		t.Fatal(err)
	}
	b := Standard(bitwardenName, a.Socket)
	if !b.Owns(link) {
		t.Error("a link to the socket isn't owned")
	}
	if !b.Owns(a.Socket) {
		t.Error("the socket itself isn't owned")
	}
	if b.Owns(filepath.Join(t.TempDir(), "other.sock")) || b.Owns("") {
		t.Error("another path is owned")
	}
}

func TestStandardHealthLists(t *testing.T) {
	a := testagent.Start(t, testagent.Approve)
	keys, err := Standard(bitwardenName, a.Socket).Health(context.Background())
	if err != nil || len(keys) != 1 || keys[0] != testKeyName {
		t.Fatalf("got %v, %v", keys, err)
	}
}

func TestStandardHealthDeadSocket(t *testing.T) {
	b := Standard(bitwardenName, filepath.Join(t.TempDir(), "dead.sock"))
	_, err := b.Health(context.Background())
	if err == nil || !strings.Contains(err.Error(), "doesn't answer") {
		t.Fatalf("got %v", err)
	}
}

// listen serves a unix socket whose connections are handled by serve.
func listen(t *testing.T, serve func(net.Conn)) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "bs-agent-") //nolint:usetesting // t.TempDir paths are too long for a unix socket
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			t.Error(rmErr)
		}
	})
	sock := filepath.Join(dir, "a.sock")
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := l.Close(); err != nil {
			t.Error(err)
		}
	})
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go serve(c)
		}
	}()
	return sock
}

func TestStandardHealthAgentHangsUp(t *testing.T) {
	sock := listen(t, func(c net.Conn) {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := Standard(bitwardenName, sock).Health(context.Background()); err == nil {
		t.Fatal("no error from an agent that hangs up")
	}
}

func TestStandardHealthAgentNeverAnswers(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	sock := listen(t, func(net.Conn) { <-release })
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := Standard(bitwardenName, sock).Health(ctx); err == nil {
		t.Fatal("no error from an agent that never answers")
	}
	if time.Since(start) > time.Second {
		t.Errorf("took %s", time.Since(start))
	}
}

func TestKindsAndNames(t *testing.T) {
	if !slices.Contains(Names(), bitwardenName) {
		t.Fatalf("names %v", Names())
	}
	k, ok := Lookup(bitwardenName)
	if !ok || k.Name != bitwardenName {
		t.Fatalf("lookup: %v %v", k.Name, ok)
	}
	if _, ok := Lookup("nope"); ok {
		t.Error("an unknown kind was found")
	}
}

func TestOpenBitwarden(t *testing.T) {
	b, err := Open(bitwardenName, "/run/bw.sock", "/home/me")
	if err != nil || b.Name() != bitwardenName || b.Socket() != "/run/bw.sock" {
		t.Fatalf("explicit socket: %v %v", b, err)
	}
	want, wantErr := bitwardenSocket("/home/me")
	b, err = Open(bitwardenName, "", "/home/me")
	if wantErr != nil {
		if err == nil {
			t.Fatal("no error where the platform has no default")
		}
		return
	}
	if err != nil || b.Socket() != want {
		t.Fatalf("default socket: %v %v", b, err)
	}
}

func TestOpenErrors(t *testing.T) {
	noDefault := Kind{
		Name:          "nodefault",
		DefaultSocket: func(string) (string, error) { return "", errors.New("no default here") },
		New:           func(s string) Backend { return Standard("nodefault", s) },
	}
	kinds := []Kind{noDefault}
	if _, err := openKind(kinds, "missing", "", "/home/me"); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Errorf("unknown kind: %v", err)
	}
	if _, err := openKind(kinds, "nodefault", "", "/home/me"); err == nil || err.Error() != "no default here" {
		t.Errorf("no default: %v", err)
	}
	if b, err := openKind(kinds, "nodefault", "/s.sock", "/home/me"); err != nil || b.Socket() != "/s.sock" {
		t.Errorf("explicit socket: %v %v", b, err)
	}
}

func TestOpenDefaults(t *testing.T) {
	withDefault := Kind{
		Name:          "here",
		DefaultSocket: func(home string) (string, error) { return home + "/here.sock", nil },
		New:           func(s string) Backend { return Standard("here", s) },
	}
	noDefault := Kind{
		Name:          "elsewhere",
		DefaultSocket: func(string) (string, error) { return "", errors.New("no default here") },
		New:           func(s string) Backend { return Standard("elsewhere", s) },
	}
	got := defaultsOf([]Kind{noDefault, withDefault}, "/home/me")
	if len(got) != 1 || got[0].Name() != "here" || got[0].Socket() != "/home/me/here.sock" {
		t.Fatalf("got %v", got)
	}
	if n := len(OpenDefaults("/home/me")); n > len(Kinds()) {
		t.Errorf("%d defaults for %d kinds", n, len(Kinds()))
	}
}
