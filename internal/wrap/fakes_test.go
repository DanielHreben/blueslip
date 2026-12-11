package wrap

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DanielHreben/blueslip/internal/config"
	"github.com/DanielHreben/blueslip/internal/notify"
	"github.com/DanielHreben/blueslip/internal/procinfo"
	"github.com/DanielHreben/blueslip/internal/runner"
	"github.com/DanielHreben/blueslip/internal/store"
)

type fakeBackend struct{ socket string }

func (fakeBackend) Name() string                                    { return "fake" }
func (b fakeBackend) Owns(s string) bool                            { return s != "" && s == b.socket }
func (fakeBackend) KeyName(context.Context, string) (string, error) { return "", nil }
func (fakeBackend) Health(context.Context) ([]string, error)        { return nil, nil }

type fakeNotifier struct {
	mu    sync.Mutex
	posts []string
}

func (n *fakeNotifier) Post(m notify.Notification) error {
	n.mu.Lock()
	n.posts = append(n.posts, m.Title+" | "+m.Subtitle+" | "+m.Body)
	n.mu.Unlock()
	return nil
}
func (n *fakeNotifier) Test() error { return nil }

type fakeProc struct {
	anc []procinfo.Proc
	tty bool
}

func (p fakeProc) Ancestors(int) ([]procinfo.Proc, error) { return p.anc, nil }
func (p fakeProc) HasTTY() bool                           { return p.tty }

type harness struct {
	env      Env
	st       *store.Files
	notes    *fakeNotifier
	out, err *bytes.Buffer
	dir      string // the repo folder the request comes from
	sock     string
	pubFile  string
	keyFile  string
	called   string // file the fake program writes its args to
}

// newHarness builds an Env with fakes; the fake real program is a shell script
// with the given body, which records its args in h.called.
func newHarness(t *testing.T, mode config.Mode, body string) *harness {
	t.Helper()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	h := &harness{dir: filepath.Join(root, "repo"), sock: filepath.Join(root, "agent.sock"), called: filepath.Join(root, "called")}
	os.MkdirAll(h.dir, 0o755)
	h.pubFile = filepath.Join(root, "work-key.pub")
	os.WriteFile(h.pubFile, []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJ7fJGZrq5XH8gqwqE1ADQZt1u6t2r2nK3YdZ6eXkX1S work-key\n"), 0o644)
	h.keyFile = filepath.Join(root, "id_file")
	os.WriteFile(h.keyFile, []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nnot really\n-----END OPENSSH PRIVATE KEY-----\n"), 0o600)
	fake := filepath.Join(root, "real-program")
	os.WriteFile(fake, []byte("#!/bin/sh\necho \"$@\" >> "+h.called+"\n"+body+"\n"), 0o755)
	st, err := store.NewFiles(filepath.Join(root, "reasons"), filepath.Join(root, "log.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	h.st, h.notes = st, &fakeNotifier{}
	h.out, h.err = &bytes.Buffer{}, &bytes.Buffer{}
	cfg := config.Defaults()
	cfg.Mode = mode
	cfg.RealSSHKeygen, cfg.RealSSH = fake, fake
	cfg.ApprovalLimit = 2 * time.Second
	paths := config.Paths{DataDir: root, Reasons: filepath.Join(root, "reasons"), Marks: filepath.Join(root, "marks"), Log: filepath.Join(root, "log.jsonl")}
	os.MkdirAll(paths.Marks, 0o700)
	h.env = Env{
		Cfg: cfg, Paths: paths, Store: st, Backend: fakeBackend{socket: h.sock}, Notifier: h.notes,
		Proc:   fakeProc{anc: []procinfo.Proc{{PID: 10, Name: "git", Args: []string{"git", "commit", "-m", "x"}}, {PID: 9, Name: "claude"}}},
		Now:    time.Now,
		Stderr: h.err,
		Getenv: func(k string) string {
			switch k {
			case "SSH_AUTH_SOCK":
				return h.sock
			case "PATH":
				return "/usr/bin:/bin"
			}
			return ""
		},
		Version: "test", Self: filepath.Join(root, "blueslip"), Wd: h.dir,
		Stdio: runner.Stdio{In: strings.NewReader(""), Out: h.out, Err: h.err},
	}
	return h
}

func (h *harness) reason(t *testing.T) {
	t.Helper()
	now := time.Now()
	if err := h.st.PutReason(store.Reason{ID: "r1", Created: now, Expires: now.Add(time.Minute), Text: "push the spec", Folder: h.dir}); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) wasCalled() bool { _, err := os.Stat(h.called); return err == nil }

func (h *harness) entries(t *testing.T) []store.Entry {
	t.Helper()
	e, err := h.st.Entries(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (h *harness) lastOutcome(t *testing.T) string {
	t.Helper()
	e := h.entries(t)
	if len(e) == 0 {
		t.Fatal("nothing logged")
	}
	return e[len(e)-1].Outcome
}
