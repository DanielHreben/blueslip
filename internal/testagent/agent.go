// Package testagent runs an SSH key agent for tests that approves, refuses,
// or never answers sign requests.
package testagent

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// Mode is how sign requests are answered.
type Mode int

const (
	// Approve signs every request.
	Approve Mode = iota
	// Refuse fails every sign request.
	Refuse
	// Hang never answers a sign request.
	Hang
)

// pubFileMode is the permission of the public key file.
const pubFileMode = 0o600

// Agent is a running test agent.
type Agent struct {
	Socket  string
	Pub     ssh.PublicKey
	PubFile string // the public key in authorized_keys format, comment "test-key"
	signs   atomic.Int64
}

// SignRequests counts the sign requests the agent received.
func (a *Agent) SignRequests() int { return int(a.signs.Load()) }

type gated struct {
	agent.ExtendedAgent

	a    *Agent
	mode Mode
	stop chan struct{}
}

func (g *gated) Sign(key ssh.PublicKey, data []byte) (*ssh.Signature, error) {
	return g.SignWithFlags(key, data, 0)
}

func (g *gated) SignWithFlags(key ssh.PublicKey, data []byte, flags agent.SignatureFlags) (*ssh.Signature, error) {
	g.a.signs.Add(1)
	switch g.mode {
	case Approve:
		sig, err := g.ExtendedAgent.SignWithFlags(key, data, flags)
		if err != nil {
			return nil, fmt.Errorf("sign: %w", err)
		}
		return sig, nil
	case Refuse:
		return nil, errors.New("refused")
	case Hang:
		<-g.stop
		return nil, errors.New("stopped")
	}
	return nil, errors.New("unknown mode")
}

// Start runs an agent with one fresh ed25519 key until the test ends. The
// socket lives under /tmp to stay within the Unix socket path limit.
func Start(tb testing.TB, mode Mode) *Agent {
	tb.Helper()
	// t.TempDir() is too long here: macOS temp paths overflow the Unix socket path limit.
	return startIn(tb, mode, "/tmp", rand.Reader)
}

// startIn is Start with the folder the agent's own folder goes in, and the
// source of the key.
func startIn(tb testing.TB, mode Mode, base string, random io.Reader) *Agent {
	tb.Helper()
	sshPub, kr := newKeyring(tb, random)
	dir, err := os.MkdirTemp(base, "ta") //nolint:usetesting // Start puts it in /tmp: see there
	if err != nil {
		tb.Fatal(err)
	}
	a := &Agent{Socket: filepath.Join(dir, "a.sock"), Pub: sshPub, PubFile: filepath.Join(dir, "key.pub")}
	authorized := ssh.MarshalAuthorizedKey(sshPub)
	line := append(bytes.TrimSuffix(authorized, []byte("\n")), []byte(" test-key\n")...)
	if err = os.WriteFile(a.PubFile, line, pubFileMode); err != nil {
		tb.Fatal(err)
	}
	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "unix", a.Socket)
	if err != nil {
		tb.Fatal(err)
	}
	stop := make(chan struct{})
	g := &gated{ExtendedAgent: kr, a: a, mode: mode, stop: stop}
	var wg sync.WaitGroup
	tb.Cleanup(func() {
		close(stop)
		err := l.Close()
		wg.Wait()
		if err = errors.Join(err, os.RemoveAll(dir)); err != nil {
			tb.Error(err)
		}
	})
	wg.Go(func() { accept(l, g, &wg) })
	return a
}

// closeConn closes c; it may already be closed by the other side or by stop, and nothing depends on the result.
func closeConn(c net.Conn) {
	c.Close() //nolint:errcheck,gosec,revive // see above
}

// newKeyring makes a keyring holding one fresh ed25519 key from random, comment "test-key".
func newKeyring(tb testing.TB, random io.Reader) (ssh.PublicKey, agent.ExtendedAgent) {
	tb.Helper()
	_, priv, err := ed25519.GenerateKey(random)
	if err != nil {
		tb.Fatal(err)
	}
	return keyringFor(tb, priv)
}

// keyringFor makes a keyring holding key, comment "test-key".
func keyringFor(tb testing.TB, key crypto.Signer) (ssh.PublicKey, agent.ExtendedAgent) {
	tb.Helper()
	//nolint:errcheck,forcetypeassert,revive // NewKeyring's keyring always is an ExtendedAgent
	kr := agent.NewKeyring().(agent.ExtendedAgent)
	sshPub, err := ssh.NewPublicKey(key.Public())
	// a key type ssh doesn't know fails both
	if err = errors.Join(err, kr.Add(agent.AddedKey{PrivateKey: key, Comment: "test-key"})); err != nil {
		tb.Fatal(err)
	}
	return sshPub, kr
}

// accept serves each connection on l until l closes. Every goroutine it starts is in wg.
func accept(l net.Listener, g *gated, wg *sync.WaitGroup) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		wg.Go(func() {
			wg.Go(func() {
				<-g.stop
				closeConn(c)
			})
			// ServeAgent ends with an error whenever the client hangs up, which is how every connection ends.
			agent.ServeAgent(g, c) //nolint:errcheck,gosec // see the comment above
			closeConn(c)
		})
	}
}
