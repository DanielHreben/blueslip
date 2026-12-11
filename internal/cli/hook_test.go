package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func hookInput(tool, command, description, cwd string) string {
	b, _ := json.Marshal(map[string]any{
		"tool_name":  tool,
		"tool_input": map[string]any{"command": command, "description": description},
		"cwd":        cwd,
	})
	return string(b)
}

func TestHookRecordsMatching(t *testing.T) {
	te := newEnv(t)
	in := hookInput("Bash", "git push origin main", "Push the spec", te.repo)
	if code := Hook(te.env, []string{"claude-code"}, strings.NewReader(in)); code != 0 {
		t.Fatalf("exit %d", code)
	}
	r, _ := te.st.MatchReason(te.repo, "", "", te.now)
	if r == nil || r.Text != "Push the spec" || r.Folder != te.repo {
		t.Fatalf("got %+v", r)
	}
}

func TestHookFallsBackToCommand(t *testing.T) {
	te := newEnv(t)
	long := "git commit -m '" + strings.Repeat("x", 200) + "'"
	Hook(te.env, []string{"claude-code"}, strings.NewReader(hookInput("Bash", long, "", te.repo)))
	r, _ := te.st.MatchReason(te.repo, "", "", te.now)
	if r == nil || utf8.RuneCountInString(r.Text) != 80 || !strings.HasPrefix(r.Text, "git commit") {
		t.Fatalf("got %+v", r)
	}
}

func TestHookIgnoresNonMatching(t *testing.T) {
	te := newEnv(t)
	Hook(te.env, []string{"claude-code"}, strings.NewReader(hookInput("Bash", "npm test", "Run tests", te.repo)))
	if r, _ := te.st.MatchReason(te.repo, "", "", te.now); r != nil {
		t.Fatalf("recorded %+v", r)
	}
}

func TestHookIgnoresOtherTools(t *testing.T) {
	te := newEnv(t)
	Hook(te.env, []string{"claude-code"}, strings.NewReader(hookInput("Read", "git push", "x", te.repo)))
	if r, _ := te.st.MatchReason(te.repo, "", "", te.now); r != nil {
		t.Fatalf("recorded %+v", r)
	}
}

func TestHookBadJSONExitsZero(t *testing.T) {
	te := newEnv(t)
	if code := Hook(te.env, []string{"claude-code"}, strings.NewReader("{nope")); code != 0 {
		t.Fatalf("exit %d", code)
	}
	te.env.Store = nil
	if code := Hook(te.env, []string{"claude-code"}, strings.NewReader(hookInput("Bash", "git push", "x", te.repo))); code != 0 {
		t.Fatalf("no store: exit %d", code)
	}
}

func TestHookTruncatesOnRuneBoundary(t *testing.T) {
	te := newEnv(t)
	cmd := "git commit -m '" + strings.Repeat("я", 100) + "'"
	Hook(te.env, []string{"claude-code"}, strings.NewReader(hookInput("Bash", cmd, "", te.repo)))
	r, _ := te.st.MatchReason(te.repo, "", "", te.now)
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
		os.MkdirAll(other, 0o755)
		cmd := strings.ReplaceAll(c.command, "OTHER", other)
		Hook(te.env, []string{"claude-code"}, strings.NewReader(hookInput("Bash", cmd, "d", te.repo)))
		if r, _ := te.st.MatchReason(other, "", "", te.now); r == nil || r.Text != "d" {
			t.Errorf("%s: no reason for the cd target: %+v", c.name, r)
		}
		if r, _ := te.st.MatchReason(te.repo, "", "", te.now); r == nil {
			t.Errorf("%s: no reason for the session's own folder", c.name)
		}
	}
}

func TestHookCdTildeExpands(t *testing.T) {
	te := newEnv(t)
	home, _ := os.UserHomeDir()
	Hook(te.env, []string{"claude-code"}, strings.NewReader(hookInput("Bash", "cd ~ && git fetch", "d", te.repo)))
	if r, _ := te.st.MatchReason(home, "", "", te.now); r == nil {
		t.Fatalf("no reason for ~")
	}
}
