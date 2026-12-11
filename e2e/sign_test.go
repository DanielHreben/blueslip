package e2e

import (
	"bytes"
	"encoding/json"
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
// the test agent in a fresh HOME.
func setup(t *testing.T, mode testagent.Mode, conf string) *world {
	t.Helper()
	w := &world{home: t.TempDir()}
	w.home, _ = filepath.EvalSymlinks(w.home)
	built := buildBinary(t)
	w.bin = filepath.Join(w.home, "bin")
	os.MkdirAll(w.bin, 0o755)
	os.Symlink(built, filepath.Join(w.bin, "blueslip-sign"))
	os.Symlink(built, filepath.Join(w.bin, "blueslip"))
	kg, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("no ssh-keygen")
	}
	w.keygen = kg
	w.agent = testagent.Start(t, mode)
	w.repo = filepath.Join(w.home, "repo")
	os.MkdirAll(w.repo, 0o755)
	w.msg = filepath.Join(w.repo, "msg")
	os.WriteFile(w.msg, []byte("hello\n"), 0o644)
	cfgDir := filepath.Join(w.home, ".config", "blueslip")
	os.MkdirAll(cfgDir, 0o755)
	base := fmt.Sprintf("bitwarden_socket = %q\nreal_ssh_keygen = %q\nterminal_apps = []\nagent_apps = []\nnotifier = \"none\"\n", w.agent.Socket, kg)
	os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte(base+conf), 0o644)
	return w
}

func (w *world) env() []string {
	return append(os.Environ(), "HOME="+w.home, "SSH_AUTH_SOCK="+w.agent.Socket, "PATH="+w.bin+":"+os.Getenv("PATH"))
}

// putReason records a reason through the binary, as an agent would.
func (w *world) putReason(t *testing.T) {
	t.Helper()
	cmd := exec.Command(filepath.Join(w.bin, "blueslip"), "lodge", "test", "--repo", w.repo)
	cmd.Dir, cmd.Env = w.repo, w.env()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("blueslip: %v %s", err, out)
	}
}

func (w *world) sign(t *testing.T) (int, string, time.Duration) {
	t.Helper()
	cmd := exec.Command(filepath.Join(w.bin, "blueslip-sign"), "-Y", "sign", "-n", "git", "-f", w.agent.PubFile, w.msg)
	cmd.Dir, cmd.Env = w.repo, w.env()
	var errb bytes.Buffer
	cmd.Stderr = &errb
	start := time.Now()
	cmd.Run()
	return cmd.ProcessState.ExitCode(), errb.String(), time.Since(start)
}

func (w *world) lastLog(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(w.home, "Library", "Logs", "blueslip", "requests.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	var m map[string]any
	json.Unmarshal([]byte(lines[len(lines)-1]), &m)
	return m
}

func TestE2ESignApproved(t *testing.T) {
	w := setup(t, testagent.Approve, "mode = \"enforce\"\n")
	w.putReason(t)
	code, stderr, _ := w.sign(t)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	signers := filepath.Join(w.home, "signers")
	pub, _ := os.ReadFile(w.agent.PubFile)
	os.WriteFile(signers, append([]byte("me "), pub...), 0o644)
	v := exec.Command(w.keygen, "-Y", "verify", "-f", signers, "-I", "me", "-n", "git", "-s", w.msg+".sig")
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
	if code, stderr, _ := w.sign(t); code != 81 || w.lastLog(t)["outcome"] != "refused-or-locked" {
		t.Fatalf("exit %d outcome %v: %s", code, w.lastLog(t)["outcome"], stderr)
	}
}

func TestE2ESignHangTimesOut(t *testing.T) {
	w := setup(t, testagent.Hang, "mode = \"enforce\"\napproval_limit = \"1s\"\n")
	w.putReason(t)
	code, stderr, took := w.sign(t)
	if code != 82 || w.lastLog(t)["outcome"] != "timed-out" {
		t.Fatalf("exit %d outcome %v: %s", code, w.lastLog(t)["outcome"], stderr)
	}
	if took > 4*time.Second {
		t.Errorf("took %s", took)
	}
}

func TestE2ESignNoReasonEnforce(t *testing.T) {
	w := setup(t, testagent.Approve, "mode = \"enforce\"\n")
	code, stderr, _ := w.sign(t)
	if code != 80 || !strings.Contains(stderr, "not a fault") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if n := w.agent.SignRequests(); n != 0 {
		t.Errorf("agent got %d sign requests", n)
	}
}
