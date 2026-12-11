package procinfo

import "testing"

func TestClassify(t *testing.T) {
	agents := []string{"claude", "codex"}
	terms := []string{"Terminal", "iTerm2"}
	p := func(names ...string) []Proc {
		var out []Proc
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
		{"agent under terminal", p("git", "zsh", "claude", "zsh", "Terminal"), true, "claude", false},
		{"terminal with tty", p("git", "zsh", "login", "Terminal"), true, "Terminal", true},
		{"terminal without tty", p("git", "zsh", "Terminal"), false, "Terminal", false},
		{"nothing known", p("git", "launchd"), true, "unknown", false},
		{"args basename", []Proc{{PID: 1, Name: "node", Args: []string{"/opt/bin/codex", "exec"}}}, true, "codex", false},
	}
	for _, c := range cases {
		app, owner := Classify(c.anc, c.tty, agents, terms)
		if app != c.wantApp || owner != c.wantOwner {
			t.Errorf("%s: got %q,%v want %q,%v", c.name, app, owner, c.wantApp, c.wantOwner)
		}
	}
}
