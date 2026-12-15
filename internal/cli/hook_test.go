package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func hookInput(t *testing.T, tool, command, description, cwd string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"tool_name":  tool,
		"tool_input": map[string]any{"command": command, "description": description},
		"cwd":        cwd,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestHookRecordsMatching(t *testing.T) {
	te := newEnv(t)
	in := hookInput(t, "Bash", "git push origin main", "Push the spec", te.repo)
	if code := Hook(&te.env, []string{claudeCodeArg}, strings.NewReader(in)); code != 0 {
		t.Fatalf("exit %d", code)
	}
	r := te.match(t, te.repo, "", "")
	if r == nil || r.Text != "Push the spec" || r.Folder != te.repo {
		t.Fatalf("got %+v", r)
	}
}

func TestHookFallsBackToCommand(t *testing.T) {
	te := newEnv(t)
	long := "git commit -m '" + strings.Repeat("x", 200) + "'"
	Hook(&te.env, []string{claudeCodeArg}, strings.NewReader(hookInput(t, "Bash", long, "", te.repo)))
	r := te.match(t, te.repo, "", "")
	if r == nil || utf8.RuneCountInString(r.Text) != 80 || !strings.HasPrefix(r.Text, "git commit") {
		t.Fatalf("got %+v", r)
	}
}

func TestHookIgnoresNonMatching(t *testing.T) {
	te := newEnv(t)
	Hook(&te.env, []string{claudeCodeArg}, strings.NewReader(hookInput(t, "Bash", "npm test", "Run tests", te.repo)))
	if r := te.match(t, te.repo, "", ""); r != nil {
		t.Fatalf("recorded %+v", r)
	}
}

func TestHookIgnoresOtherTools(t *testing.T) {
	te := newEnv(t)
	Hook(&te.env, []string{claudeCodeArg}, strings.NewReader(hookInput(t, "Read", "git push", "x", te.repo)))
	if r := te.match(t, te.repo, "", ""); r != nil {
		t.Fatalf("recorded %+v", r)
	}
}

func TestHookBadJSONExitsZero(t *testing.T) {
	te := newEnv(t)
	if code := Hook(&te.env, []string{claudeCodeArg}, strings.NewReader("{nope")); code != 0 {
		t.Fatalf("exit %d", code)
	}
	te.env.Store = nil
	in := hookInput(t, "Bash", "git push", "x", te.repo)
	if code := Hook(&te.env, []string{claudeCodeArg}, strings.NewReader(in)); code != 0 {
		t.Fatalf("no store: exit %d", code)
	}
}

func TestHookTruncatesOnRuneBoundary(t *testing.T) {
	te := newEnv(t)
	cmd := "git commit -m '" + strings.Repeat("я", 100) + "'"
	Hook(&te.env, []string{claudeCodeArg}, strings.NewReader(hookInput(t, "Bash", cmd, "", te.repo)))
	r := te.match(t, te.repo, "", "")
	if r == nil || !utf8.ValidString(r.Text) || utf8.RuneCountInString(r.Text) != 80 {
		t.Fatalf("got %q", r)
	}
}

func TestCLIIDsAreLong(t *testing.T) {
	if id := newID(); len(id) != 16 {
		t.Fatalf("id %q", id)
	}
}

func TestHookFollowsCd(t *testing.T) {
	for _, c := range []struct{ name, command string }{
		{"absolute", "cd OTHER && git commit -m x"},
		{"quoted", `cd "OTHER" && git push`},
		{"relative", "cd ../other && git commit -m x"},
		{"after another step", "git status; cd OTHER && git push"},
	} {
		te := newEnv(t)
		other := filepath.Join(filepath.Dir(te.repo), "other")
		mustMkdirAll(t, other, 0o755)
		cmd := strings.ReplaceAll(c.command, "OTHER", other)
		Hook(&te.env, []string{claudeCodeArg}, strings.NewReader(hookInput(t, "Bash", cmd, "d", te.repo)))
		if r := te.match(t, other, "", ""); r == nil || r.Text != "d" {
			t.Errorf("%s: no reason for the cd target: %+v", c.name, r)
		}
		if r := te.match(t, te.repo, "", ""); r == nil {
			t.Errorf("%s: no reason for the session's own folder", c.name)
		}
	}
}

func TestHookCdTildeExpands(t *testing.T) {
	te := newEnv(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	Hook(&te.env, []string{claudeCodeArg}, strings.NewReader(hookInput(t, "Bash", "cd ~ && git fetch", "d", te.repo)))
	if r := te.match(t, home, "", ""); r == nil {
		t.Fatal("no reason for ~")
	}
}

func TestHookNamesTheAgents(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "name the agent: " + claudeCodeArg},
		{[]string{"nope"}, `no integration "nope"; there's ` + claudeCodeArg},
	} {
		te := newEnv(t)
		if code := Hook(&te.env, c.args, strings.NewReader("")); code != 0 || !strings.Contains(te.err.String(), c.want) {
			t.Errorf("%q: exit %d: %q", c.args, code, te.err)
		}
	}
}

func TestHookWithoutCwdUsesTheWorkingFolder(t *testing.T) {
	te := newEnv(t)
	Hook(&te.env, []string{claudeCodeArg}, strings.NewReader(hookInput(t, "Bash", "git push", "d", "")))
	if r := te.match(t, te.repo, "", ""); r == nil || r.Text != "d" {
		t.Fatalf("got %+v", r)
	}
}

func TestHookLodgesOncePerFolder(t *testing.T) {
	for _, c := range []struct{ name, command string }{
		{"same folder", "cd . && git push"},
		{"back", "cd - && git push"},
		{"empty quotes", `cd "" && git push`},
	} {
		te := newEnv(t)
		Hook(&te.env, []string{claudeCodeArg}, strings.NewReader(hookInput(t, "Bash", c.command, "d", te.repo)))
		if n := te.slips(t); n != 1 {
			t.Errorf("%s: %d slips", c.name, n)
		}
	}
}

func TestHookCdTildeWithoutHome(t *testing.T) {
	te := newEnv(t)
	t.Setenv("HOME", "")
	Hook(&te.env, []string{claudeCodeArg}, strings.NewReader(hookInput(t, "Bash", "cd ~/x && git push", "d", te.repo)))
	if n := te.slips(t); n != 1 {
		t.Fatalf("%d slips", n)
	}
}

func TestHookStoreFailsQuietly(t *testing.T) {
	te := newEnv(t)
	te.env.Store = failStore{}
	in := hookInput(t, "Bash", "git push", "d", te.repo)
	if code := Hook(&te.env, []string{claudeCodeArg}, strings.NewReader(in)); code != 0 ||
		!strings.Contains(te.err.String(), "blueslip: hook: broken") {
		t.Fatalf("exit %d: %q", code, te.err)
	}
}

func TestHookFollowsEveryCd(t *testing.T) {
	te := newEnv(t)
	one, two := filepath.Join(filepath.Dir(te.repo), "one"), filepath.Join(filepath.Dir(te.repo), "two")
	mustMkdirAll(t, one, 0o755)
	mustMkdirAll(t, two, 0o755)
	cmd := "cd " + one + " && git fetch; cd " + two + " && git push"
	Hook(&te.env, []string{claudeCodeArg}, strings.NewReader(hookInput(t, "Bash", cmd, "d", te.repo)))
	for _, dir := range []string{te.repo, one, two} {
		if r := te.match(t, dir, "", ""); r == nil {
			t.Errorf("no reason for %s", dir)
		}
	}
}
