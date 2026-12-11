package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/DanielHreben/blueslip/internal/config"
	"github.com/DanielHreben/blueslip/internal/notify"
	"github.com/DanielHreben/blueslip/internal/procinfo"
	"github.com/DanielHreben/blueslip/internal/store"
	"github.com/DanielHreben/blueslip/internal/wrap"
)

type proc struct{}

func (proc) Ancestors(int) ([]procinfo.Proc, error) {
	return []procinfo.Proc{{PID: 2, Name: "zsh"}, {PID: 1, Name: "codex"}}, nil
}
func (proc) HasTTY() bool { return false }

type testEnv struct {
	env  wrap.Env
	st   *store.Files
	err  *bytes.Buffer
	repo string
	now  time.Time
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	repo := filepath.Join(root, "repo")
	os.MkdirAll(filepath.Join(repo, "sub"), 0o755)
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	st, err := store.NewFiles(filepath.Join(root, "reasons"), filepath.Join(root, "log.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	te := &testEnv{st: st, err: &bytes.Buffer{}, repo: repo, now: time.Date(2026, 11, 10, 14, 0, 0, 0, time.Local)}
	te.env = wrap.Env{
		Cfg: config.Defaults(), Store: st, Notifier: notify.NewNone(), Proc: proc{},
		Now: func() time.Time { return te.now }, Stderr: te.err, Getenv: func(string) string { return "" },
		Paths: config.Paths{Reasons: filepath.Join(root, "reasons"), Log: filepath.Join(root, "log.jsonl"), Marks: filepath.Join(root, "marks")},
		Wd:    filepath.Join(repo, "sub"),
	}
	return te
}
