// Package testagent runs an SSH key agent for tests that approves, refuses,
// or never answers sign requests.
package testagent

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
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
	Approve Mode = iota
	Refuse
	Hang
)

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
	case Refuse:
		return nil, errors.New("refused")
	case Hang:
		<-g.stop
		return nil, errors.New("stopped")
	}
	return g.ExtendedAgent.SignWithFlags(key, data, flags)
}

// Start runs an agent with one fresh ed25519 key until the test ends. The
// socket lives under /tmp to stay within the Unix socket path limit.
func Start(t testing.TB, mode Mode) *Agent {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	kr := agent.NewKeyring()
	if err := kr.Add(agent.AddedKey{PrivateKey: priv, Comment: "test-key"}); err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("/tmp", "ta")
	if err != nil {
		t.Fatal(err)
	}
	a := &Agent{Socket: filepath.Join(dir, "a.sock"), Pub: sshPub, PubFile: filepath.Join(dir, "key.pub")}
	line := append(ssh.MarshalAuthorizedKey(sshPub)[:len(ssh.MarshalAuthorizedKey(sshPub))-1], []byte(" test-key\n")...)
	if err := os.WriteFile(a.PubFile, line, 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", a.Socket)
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	g := &gated{ExtendedAgent: kr.(agent.ExtendedAgent), a: a, mode: mode, stop: stop}
	var wg sync.WaitGroup
	t.Cleanup(func() {
		close(stop)
		l.Close()
		wg.Wait()
		os.RemoveAll(dir)
	})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				go func() { <-stop; c.Close() }()
				agent.ServeAgent(g, c)
				c.Close()
			}()
		}
	}()
	return a
}
