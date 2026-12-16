package e2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DanielHreben/blueslip/internal/testagent"
)

type world struct {
	home, bin, repo, msg, keygen string
	agent                        *testagent.Agent
}

// setup builds the binary, links it as blueslip-sign, and writes a config for
// the test agent, as Bitwarden's, in a fresh HOME.
func setup(t *testing.T, mode testagent.Mode, conf string) *world {
	t.Helper()
	return setupAs(t, mode, conf, "bitwarden")
}

// setupAs is setup with the test agent listed as the given back-end.
func setupAs(t *testing.T, mode testagent.Mode, conf, backendName string) *world {
	t.Helper()
	w := &world{home: t.TempDir()}
	home, err := filepath.EvalSymlinks(w.home)
	if err != nil {
		t.Fatal(err)
	}
	w.home = home
	built := buildBinary(t)
	w.bin = filepath.Join(w.home, "bin")
	mustMkdirAll(t, w.bin)
	mustSymlink(t, built, filepath.Join(w.bin, "blueslip-sign"))
	mustSymlink(t, built, filepath.Join(w.bin, "blueslip"))
	kg, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("no ssh-keygen")
	}
	w.keygen = kg
	w.agent = testagent.Start(t, mode)
	w.repo = filepath.Join(w.home, "repo")
	mustMkdirAll(t, w.repo)
	w.msg = filepath.Join(w.repo, "msg")
	mustWriteFile(t, w.msg, []byte("hello\n"))
	cfgDir := filepath.Join(w.home, ".config", "blueslip")
	mustMkdirAll(t, cfgDir)
	base := fmt.Sprintf("real_ssh_keygen = %q\nterminal_apps = []\nagent_apps = []\nnotifier = \"none\"\n", kg)
	// The key agent's table comes last: every key after a table header belongs to the table.
	agentTable := fmt.Sprintf("[[key_agent]]\nbackend = %q\nsocket = %q\n", backendName, w.agent.Socket)
	mustWriteFile(t, filepath.Join(cfgDir, "config.toml"), []byte(base+conf+agentTable))
	return w
}

func (w *world) env() []string {
	return append(os.Environ(), "HOME="+w.home, "SSH_AUTH_SOCK="+w.agent.Socket, "PATH="+w.bin+":"+os.Getenv("PATH"))
}

// putReason records a reason through the binary, as an agent would.
func (w *world) putReason(t *testing.T) {
	t.Helper()
	//nolint:gosec // runs the binary this test built, in its own temp HOME
	cmd := exec.CommandContext(t.Context(), filepath.Join(w.bin, "blueslip"), "lodge", "test", "--repo", w.repo)
	cmd.Dir, cmd.Env = w.repo, w.env()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("blueslip: %v %s", err, out)
	}
}

// signResult is how a blueslip-sign run ended.
type signResult struct {
	code   int
	stderr string
	took   time.Duration
}

func (w *world) sign(t *testing.T) signResult {
	t.Helper()
	return w.signWith(t, w.agent.PubFile)
}

// signWith runs blueslip-sign as git does, with keyFile as -f.
func (w *world) signWith(t *testing.T, keyFile string) signResult {
	t.Helper()
	//nolint:gosec // runs the binary this test built, in its own temp HOME
	cmd := exec.CommandContext(
		t.Context(), filepath.Join(w.bin, "blueslip-sign"), "-Y", "sign", "-n", "git", "-f", keyFile, w.msg,
	)
	cmd.Dir, cmd.Env = w.repo, w.env()
	var errb bytes.Buffer
	cmd.Stderr = &errb
	start := time.Now()
	var exitErr *exec.ExitError
	if err := cmd.Run(); err != nil && !errors.As(err, &exitErr) { // a non-zero exit is an answer, not a failure
		t.Fatal(err)
	}
	return signResult{code: cmd.ProcessState.ExitCode(), stderr: errb.String(), took: time.Since(start)}
}

func (w *world) lastLog(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(w.home, "Library", "Logs", "blueslip", "requests.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	var m map[string]any
	if err = json.Unmarshal([]byte(lines[len(lines)-1]), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestE2ESignApproved(t *testing.T) {
	w := setup(t, testagent.Approve, "mode = \"enforce\"\n")
	w.putReason(t)
	if res := w.sign(t); res.code != 0 {
		t.Fatalf("exit %d: %s", res.code, res.stderr)
	}
	signers := filepath.Join(w.home, "signers")
	pub, err := os.ReadFile(w.agent.PubFile)
	if err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, signers, append([]byte("me "), pub...))
	//nolint:gosec // runs the ssh-keygen found on PATH, on files in this test's temp dir
	v := exec.CommandContext(
		t.Context(), w.keygen, "-Y", "verify", "-f", signers, "-I", "me", "-n", "git", "-s", w.msg+".sig",
	)
	v.Stdin = bytes.NewReader([]byte("hello\n"))
	if out, err := v.CombinedOutput(); err != nil {
		t.Fatalf("signature doesn't verify: %v %s", err, out)
	}
	if got := w.lastLog(t)["outcome"]; got != "approved" {
		t.Errorf("outcome %v", got)
	}
}

func TestE2ESignRefused(t *testing.T) {
	w := setup(t, testagent.Refuse, "mode = \"enforce\"\n")
	w.putReason(t)
	if res := w.sign(t); res.code != 81 || w.lastLog(t)["outcome"] != "refused-or-locked" {
		t.Fatalf("exit %d outcome %v: %s", res.code, w.lastLog(t)["outcome"], res.stderr)
	}
}

func TestE2ESignHangTimesOut(t *testing.T) {
	w := setup(t, testagent.Hang, "mode = \"enforce\"\napproval_limit = \"1s\"\n")
	w.putReason(t)
	res := w.sign(t)
	if res.code != 82 || w.lastLog(t)["outcome"] != "timed-out" {
		t.Fatalf("exit %d outcome %v: %s", res.code, w.lastLog(t)["outcome"], res.stderr)
	}
	if res.took > 4*time.Second {
		t.Errorf("took %s", res.took)
	}
}

func TestE2ESignNoReasonEnforce(t *testing.T) {
	w := setup(t, testagent.Approve, "mode = \"enforce\"\n")
	res := w.sign(t)
	if res.code != 80 || !strings.Contains(res.stderr, "not a fault") {
		t.Fatalf("exit %d: %s", res.code, res.stderr)
	}
	if n := w.agent.SignRequests(); n != 0 {
		t.Errorf("agent got %d sign requests", n)
	}
}
