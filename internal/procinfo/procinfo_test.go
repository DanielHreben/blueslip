package procinfo

import "testing"

const (
	termApp  = "Terminal"
	codexApp = "codex"
)

func TestClassify(t *testing.T) {
	agents := []string{"claude", codexApp}
	terms := []string{termApp, "iTerm2"}
	p := func(names ...string) []Proc {
		out := make([]Proc, 0, len(names))
		for i, n := range names {
			out = append(out, Proc{PID: 100 + i, Name: n})
		}
		return out
	}
	cases := []struct {
		name      string
		anc       []Proc
		tty       bool
		wantApp   string
		wantOwner bool
	}{
		{"agent under terminal", p("git", "zsh", "claude", "zsh", termApp), true, "claude", false},
		{"terminal with tty", p("git", "zsh", "login", termApp), true, termApp, true},
		{"terminal without tty", p("git", "zsh", termApp), false, termApp, false},
		{"nothing known", p("git", "launchd"), true, "unknown", false},
		{"nearest agent", p("git", codexApp, "zsh", "claude"), true, codexApp, false},
		{"nearest terminal", p("git", "iTerm2", "zsh", termApp), true, "iTerm2", true},
		{"args basename", []Proc{{PID: 1, Name: "node", Args: []string{"/opt/bin/codex", "exec"}}}, true, "codex", false},
	}
	for _, c := range cases {
		app, owner := Classify(c.anc, c.tty, agents, terms)
		if app != c.wantApp || owner != c.wantOwner {
			t.Errorf("%s: got %q,%v want %q,%v", c.name, app, owner, c.wantApp, c.wantOwner)
		}
	}
}
