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

	"github.com/DanielHreben/blueslip/internal/jsonedit"
	"github.com/DanielHreben/blueslip/internal/testagent"
)

// installWorld is a fresh HOME with blueslip built into a folder of its own,
// as a package manager would put it, Claude Code's settings folder, and a
// git config of its own.
type installWorld struct {
	home, bin, gitconfig string
	agent                *testagent.Agent
}

func newInstallWorld(t *testing.T, conf string) *installWorld {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &installWorld{home: home, gitconfig: filepath.Join(home, ".gitconfig")}
	w.bin = filepath.Join(home, "opt", "bin", "blueslip")
	mustMkdirAll(t, filepath.Dir(w.bin))
	if err := os.Rename(buildBinary(t), w.bin); err != nil {
		t.Fatal(err)
	}
	mustMkdirAll(t, filepath.Join(home, ".claude"))
	w.agent = testagent.Start(t, testagent.Approve)
	cfgDir := filepath.Join(home, ".config", "blueslip")
	mustMkdirAll(t, cfgDir)
	// terminal_apps names script(1), which gives uninstall the terminal it needs.
	base := "notifier = \"none\"\nagent_apps = []\nterminal_apps = [\"script\"]\n" + conf
	agentTable := fmt.Sprintf("[[key_agent]]\nbackend = \"bitwarden\"\nsocket = %q\n", w.agent.Socket)
	mustWriteFile(t, filepath.Join(cfgDir, "config.toml"), []byte(base+agentTable))
	return w
}

// env is this process's environment with the world's HOME, PATH and git config.
func (w *installWorld) env() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_CONFIG_GLOBAL=") {
			env = append(env, kv)
		}
	}
	path := filepath.Join(w.home, ".local", "bin") + ":" + filepath.Dir(w.bin) + ":" + os.Getenv("PATH")
	return append(env, "HOME="+w.home, "PATH="+path, "GIT_CONFIG_GLOBAL="+w.gitconfig,
		"SSH_AUTH_SOCK="+w.agent.Socket)
}

// ran is how a command ended: its exit code and its stdout and stderr together.
type ran struct {
	code int
	out  string
}

// run runs a command in the world.
func (w *installWorld) run(t *testing.T, stdin, name string, args ...string) ran {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...) //nolint:gosec // G204: programs this test built or chose
	cmd.Dir, cmd.Env, cmd.Stdin = w.home, w.env(), strings.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	var exitErr *exec.ExitError
	if err := cmd.Run(); err != nil && !errors.As(err, &exitErr) {
		t.Fatal(err)
	}
	return ran{code: cmd.ProcessState.ExitCode(), out: out.String()}
}

func (w *installWorld) gitGet(t *testing.T, key string) string {
	t.Helper()
	return strings.TrimSpace(w.run(t, "", "git", "config", "--global", "--get", key).out)
}

func (w *installWorld) link(name string) string { return filepath.Join(w.home, ".local", "bin", name) }

func (w *installWorld) settings() string { return filepath.Join(w.home, ".claude", "settings.json") }

func readString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: a file in the test's temp HOME
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const opusSettings = "{\n    \"model\": \"opus\"\n}\n"

// installAll runs install --yes and checks its links, git setting and hook.
func (w *installWorld) installAll(t *testing.T) {
	t.Helper()
	r := w.run(t, "", w.bin, "install", "--yes")
	if !strings.Contains(r.out, "blueslip install will:") || !strings.Contains(r.out, "blueslip install can also:") {
		t.Fatalf("exit %d:\n%s", r.code, r.out)
	}
	for _, name := range []string{"ssh", "blueslip", "blueslip-sign", "scp", "sftp"} {
		if dest, err := os.Readlink(w.link(name)); err != nil || dest != w.bin {
			t.Errorf("%s → %q, %v", name, dest, err)
		}
	}
	if got := w.gitGet(t, "core.sshCommand"); got != w.link("ssh") {
		t.Errorf("core.sshCommand %q", got)
	}
	settings := readString(t, w.settings())
	if !strings.Contains(settings, w.link("blueslip")+" hook claude-code") ||
		!strings.Contains(settings, "\n    \"model\": \"opus\"") {
		t.Fatalf("settings:\n%s", settings)
	}
}

func TestE2EInstallAndUninstall(t *testing.T) {
	w := newInstallWorld(t, "")
	mustWriteFile(t, w.settings(), []byte(opusSettings))
	w.installAll(t)
	r := w.run(t, "", "script", "-q", "/dev/null", w.bin, "uninstall", "--yes")
	if r.code != 0 {
		t.Fatalf("uninstall: exit %d:\n%s", r.code, r.out)
	}
	if _, err := os.Lstat(w.link("ssh")); !os.IsNotExist(err) {
		t.Error("the ssh link is still there")
	}
	if got := w.gitGet(t, "core.sshCommand"); got != "" {
		t.Errorf("core.sshCommand %q", got)
	}
	if got := readString(t, w.settings()); got != opusSettings {
		t.Errorf("settings after uninstall:\n%s", got)
	}
}

func TestE2EUninstallRefusedWithoutATerminal(t *testing.T) {
	w := newInstallWorld(t, "")
	w.run(t, "", w.bin, "install", "--yes")
	r := w.run(t, "", w.bin, "uninstall", "--yes")
	if r.code != 1 || !strings.Contains(r.out, "owner's own terminal") {
		t.Fatalf("exit %d:\n%s", r.code, r.out)
	}
	if _, err := os.Lstat(w.link("ssh")); err != nil {
		t.Error("uninstall changed something")
	}
}

// hookCall is Claude Code's PreToolUse input for a Bash command.
func hookCall(t *testing.T, command, description, cwd string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"tool_name":  "Bash",
		"tool_input": map[string]string{"command": command, "description": description},
		"cwd":        cwd,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestE2EInstalledHookLodgesASlip(t *testing.T) {
	w := newInstallWorld(t, "")
	w.run(t, "", w.bin, "install", "--yes")
	repo := filepath.Join(w.home, "repo")
	mustMkdirAll(t, repo)
	// Run the hook's command line as Claude Code would, through a shell.
	root, err := jsonedit.Parse([]byte(readString(t, w.settings())))
	if err != nil {
		t.Fatal(err)
	}
	command := root.Get("hooks").Get("PreToolUse").Elems()[0].Get("hooks").Elems()[0].Get("command").String()
	r := w.run(t, hookCall(t, "git push origin main", "Push the release notes", repo), "sh", "-c", command)
	if r.code != 0 || r.out != "" {
		t.Fatalf("hook: exit %d: %q", r.code, r.out)
	}
	reasons := filepath.Join(w.home, "Library", "Application Support", "blueslip", "reasons")
	slips, err := os.ReadDir(reasons)
	if err != nil || len(slips) != 1 {
		t.Fatalf("slips %v, %v", slips, err)
	}
	slip := readString(t, filepath.Join(reasons, slips[0].Name()))
	if !strings.Contains(slip, "Push the release notes") || !strings.Contains(slip, `"app":"claude"`) {
		t.Errorf("slip %s", slip)
	}
}

func TestE2ELodgeCapsTheLifetime(t *testing.T) {
	w := newInstallWorld(t, "reason_ttl_max = \"5m\"\n")
	r := w.run(t, "", w.bin, "lodge", "long job", "--ttl", "2h")
	if r.code != 0 || !strings.Contains(r.out, "longer than reason_ttl_max; the slip lasts 5m0s") {
		t.Fatalf("exit %d:\n%s", r.code, r.out)
	}
}

func TestE2EDoctorReportsTheKeyAgent(t *testing.T) {
	w := newInstallWorld(t, "")
	r := w.run(t, "", w.bin, "doctor")
	if !strings.Contains(r.out, "ok   key agent") || !strings.Contains(r.out, w.agent.Socket) {
		t.Fatalf("doctor:\n%s", r.out)
	}
}
