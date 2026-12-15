package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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
	root := realTempDir(t)
	repo := filepath.Join(root, "repo")
	mustMkdirAll(t, filepath.Join(repo, "sub"), 0o755)
	mustGit(t, "init", "-q", repo)
	st, err := store.NewFiles(filepath.Join(root, "reasons"), filepath.Join(root, "log.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	te := &testEnv{st: st, err: &bytes.Buffer{}, repo: repo, now: time.Date(2026, 11, 10, 14, 0, 0, 0, time.UTC)}
	te.env = wrap.Env{
		Cfg: config.Defaults(), Store: st, Notifier: notify.None{}, Proc: proc{},
		Now: func() time.Time { return te.now }, Stderr: te.err, Getenv: func(string) string { return "" },
		Paths: config.Paths{
			Reasons: filepath.Join(root, "reasons"), Log: filepath.Join(root, "log.jsonl"), Marks: filepath.Join(root, "marks"),
		},
		Wd: filepath.Join(repo, "sub"),
	}
	return te
}

// Names the tests repeat.
const (
	claudeCodeArg = "claude-code"
	flagKey       = "--key"
	flagYes       = "--yes"
	keyName       = "work-key"
	appClaude     = "claude"
	reasonDeploy  = "deploy"
	flagTTL       = "--ttl"
	verbDoctor    = "doctor"
	verbMark      = "mark"
	pushSpec      = "push the spec"
	verbLodge     = "lodge"
	appTerminal   = "Terminal"
	sshVerbose    = "ssh -v"
	envGitConfig  = "GIT_CONFIG_GLOBAL"
	envPath       = "PATH"
)

// match is the newest reason for folder, key and target at the test's clock, or nil.
func (te *testEnv) match(t *testing.T, folder, key, target string) *store.Reason {
	t.Helper()
	r, err := te.st.MatchReason(folder, key, target, te.now)
	if err != nil {
		t.Fatalf("MatchReason: %v", err)
	}
	return r
}

func (te *testEnv) appendEntry(t *testing.T, e *store.Entry) {
	t.Helper()
	if err := te.st.Append(*e); err != nil {
		t.Fatalf("Append: %v", err)
	}
}

func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func mustMkdirAll(t *testing.T, dir string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(dir, mode); err != nil {
		t.Fatal(err)
	}
}

func mustWriteExecutable(t *testing.T, path, content string) {
	t.Helper()
	//nolint:gosec // G306: a fake program must be executable
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

// readFile reads a file the test made in a temp folder.
func readFile(path string) ([]byte, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: the tests read back files they made themselves
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return b, nil
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := readFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// gitCommand is git with test-chosen arguments, which is what these tests run.
func gitCommand(env []string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(context.Background(), "git", args...) //nolint:gosec // G204: git in a temp folder
	cmd.Env = env
	return cmd
}

// mustGit runs git with this process's environment and fails the test if git does.
func mustGit(t *testing.T, args ...string) {
	t.Helper()
	if out, err := gitCommand(nil, args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// gitOutput is git's stdout; a git that exits non-zero (a key that isn't set) gives "".
func gitOutput(t *testing.T, env []string, args ...string) string {
	t.Helper()
	out, err := gitCommand(env, args...).Output()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		t.Fatal(err)
	}
	return string(out)
}

// errBroken is what the failing fakes return.
var errBroken = errors.New("broken")

// failWriter fails every write, like a reader that went away.
type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errBroken }

// failStore can't save a slip or read the log.
type failStore struct{ store.Store }

func (failStore) PutReason(store.Reason) error             { return errBroken }
func (failStore) Entries(time.Time) ([]store.Entry, error) { return nil, errBroken }

// slips is how many slips the store holds: one file each.
func (te *testEnv) slips(t *testing.T) int {
	t.Helper()
	files, err := os.ReadDir(te.env.Paths.Reasons)
	if err != nil {
		t.Fatal(err)
	}
	return len(files)
}

// lockDir makes dir read-only for the rest of the test, so nothing can be made or removed in it.
func lockDir(t *testing.T, dir string) {
	t.Helper()
	//nolint:gosec // G302: a folder the test owns, made read-only on purpose
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		//nolint:gosec // G302: gives the folder back its usual mode so the temp dir can be cleaned up
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Error(err)
		}
	})
}
