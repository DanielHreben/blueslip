package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestReasonRecordsWithRepoTopLevel(t *testing.T) {
	te := newEnv(t)
	if code := Reason(te.env, []string{"push the spec"}); code != 0 {
		t.Fatalf("exit %d: %s", code, te.err)
	}
	r, _ := te.st.MatchReason(te.repo, "", "", te.now)
	if r == nil || r.Text != "push the spec" || r.Folder != te.repo || r.App != "codex" || !r.Expires.Equal(te.now.Add(2*time.Minute)) {
		t.Fatalf("got %+v", r)
	}
	if !strings.Contains(te.err.String(), "slip lodged for") {
		t.Errorf("stderr %q", te.err)
	}
}

func TestReasonFlags(t *testing.T) {
	te := newEnv(t)
	code := Reason(te.env, []string{"deploy", "--key", "work-key", "--to", "server.example.com", "--ttl", "5m"})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, te.err)
	}
	r, _ := te.st.MatchReason(te.repo, "work-key", "server.example.com", te.now)
	if r == nil || !r.Expires.Equal(te.now.Add(5*time.Minute)) {
		t.Fatalf("got %+v", r)
	}
	te2 := newEnv(t)
	Reason(te2.env, []string{"sign", "--repo", te2.repo})
	r, _ = te2.st.MatchReason(te2.repo, "k", te2.repo, te2.now)
	if r == nil || r.Target != te2.repo || r.Folder != te2.repo {
		t.Fatalf("--repo: got %+v", r)
	}
}

func TestReasonEmptyIsError(t *testing.T) {
	te := newEnv(t)
	for _, args := range [][]string{{""}, {"  "}, {}} {
		if code := Reason(te.env, args); code != 2 {
			t.Errorf("%q: exit %d", args, code)
		}
	}
}

func TestLodgeRecords(t *testing.T) {
	te := newEnv(t)
	// flags before and after the reason
	if code := Main(te.env, "blueslip", []string{"lodge", "--key", "k", "deploy", "--to", "server.example.com"}, strings.NewReader(""), &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit %d: %s", code, te.err)
	}
	if r, _ := te.st.MatchReason(te.repo, "k", "server.example.com", te.now); r == nil || r.Text != "deploy" {
		t.Fatalf("got %+v", r)
	}
}

func TestLodgeReasonNamedLikeSubcommand(t *testing.T) {
	te := newEnv(t)
	if code := Main(te.env, "blueslip", []string{"lodge", "doctor"}, strings.NewReader(""), &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit %d: %s", code, te.err)
	}
	if r, _ := te.st.MatchReason(te.repo, "", "", te.now); r == nil || r.Text != "doctor" {
		t.Fatalf("got %+v", r)
	}
}

func TestNoVerbIsUsageError(t *testing.T) {
	for _, args := range [][]string{{}, {"push the spec"}, {"--", "push the spec"}, {"lodg", "x"}} {
		te := newEnv(t)
		if code := Main(te.env, "blueslip", args, strings.NewReader(""), &bytes.Buffer{}); code != 2 {
			t.Errorf("%q: exit %d", args, code)
		}
		if !strings.Contains(te.err.String(), `usage: blueslip lodge "<why>"`) {
			t.Errorf("%q: stderr %q", args, te.err)
		}
		if r, _ := te.st.MatchReason(te.repo, "", "", te.now); r != nil {
			t.Errorf("%q: recorded %+v", args, r)
		}
	}
}

func TestLodgeWithoutReasonIsError(t *testing.T) {
	for _, args := range [][]string{{"lodge"}, {"lodge", "--key", "k"}, {"lodge", "  "}} {
		te := newEnv(t)
		if code := Main(te.env, "blueslip", args, strings.NewReader(""), &bytes.Buffer{}); code != 2 {
			t.Errorf("%q: exit %d", args, code)
		}
		if !strings.Contains(te.err.String(), `blueslip lodge "push the spec"`) {
			t.Errorf("%q: stderr %q", args, te.err)
		}
	}
}

func TestNoVerbHint(t *testing.T) {
	for _, c := range []struct {
		args []string
		hint string
	}{
		{[]string{"push the spec"}, `blueslip: did you mean: blueslip lodge "push the spec"`},
		{[]string{"deploy the site", "--key", "deploy"}, `blueslip: did you mean: blueslip lodge "deploy the site" --key deploy`},
		{[]string{"lodg", "x"}, ""},
		{[]string{}, ""},
	} {
		te := newEnv(t)
		Main(te.env, "blueslip", c.args, strings.NewReader(""), &bytes.Buffer{})
		got := strings.Contains(te.err.String(), "did you mean")
		if c.hint == "" && got || c.hint != "" && !strings.Contains(te.err.String(), c.hint) {
			t.Errorf("%q: stderr %q", c.args, te.err)
		}
	}
}
