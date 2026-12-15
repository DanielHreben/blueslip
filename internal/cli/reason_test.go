package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestReasonRecordsWithRepoTopLevel(t *testing.T) {
	te := newEnv(t)
	if code := Reason(&te.env, []string{pushSpec}); code != 0 {
		t.Fatalf("exit %d: %s", code, te.err)
	}
	r := te.match(t, te.repo, "", "")
	if r == nil || r.Text != pushSpec || r.Folder != te.repo || r.App != "codex" ||
		!r.Expires.Equal(te.now.Add(2*time.Minute)) {
		t.Fatalf("got %+v", r)
	}
	if !strings.Contains(te.err.String(), "slip lodged for") {
		t.Errorf("stderr %q", te.err)
	}
}

func TestReasonFlags(t *testing.T) {
	te := newEnv(t)
	code := Reason(&te.env, []string{reasonDeploy, flagKey, keyName, "--to", "server.example.com", "--ttl", "5m"})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, te.err)
	}
	r := te.match(t, te.repo, keyName, "server.example.com")
	if r == nil || !r.Expires.Equal(te.now.Add(5*time.Minute)) {
		t.Fatalf("got %+v", r)
	}
	te2 := newEnv(t)
	Reason(&te2.env, []string{"sign", "--repo", te2.repo})
	r = te2.match(t, te2.repo, "k", te2.repo)
	if r == nil || r.Target != te2.repo || r.Folder != te2.repo {
		t.Fatalf("--repo: got %+v", r)
	}
}

func TestReasonEmptyIsError(t *testing.T) {
	te := newEnv(t)
	for _, args := range [][]string{{""}, {"  "}, {}} {
		if code := Reason(&te.env, args); code != 2 {
			t.Errorf("%q: exit %d", args, code)
		}
	}
}

func TestLodgeRecords(t *testing.T) {
	te := newEnv(t)
	// flags before and after the reason
	args := []string{verbLodge, flagKey, "k", reasonDeploy, "--to", "server.example.com"}
	if code := Main(&te.env, "blueslip", args, strings.NewReader(""), &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit %d: %s", code, te.err)
	}
	if r := te.match(t, te.repo, "k", "server.example.com"); r == nil || r.Text != reasonDeploy {
		t.Fatalf("got %+v", r)
	}
}

func TestLodgeReasonNamedLikeSubcommand(t *testing.T) {
	te := newEnv(t)
	args := []string{verbLodge, "doctor"}
	if code := Main(&te.env, "blueslip", args, strings.NewReader(""), &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit %d: %s", code, te.err)
	}
	if r := te.match(t, te.repo, "", ""); r == nil || r.Text != "doctor" {
		t.Fatalf("got %+v", r)
	}
}

func TestNoVerbIsUsageError(t *testing.T) {
	for _, args := range [][]string{{}, {pushSpec}, {"--", pushSpec}, {"lodg", "x"}} {
		te := newEnv(t)
		if code := Main(&te.env, "blueslip", args, strings.NewReader(""), &bytes.Buffer{}); code != 2 {
			t.Errorf("%q: exit %d", args, code)
		}
		if !strings.Contains(te.err.String(), `usage: blueslip lodge "<why>"`) {
			t.Errorf("%q: stderr %q", args, te.err)
		}
		if r := te.match(t, te.repo, "", ""); r != nil {
			t.Errorf("%q: recorded %+v", args, r)
		}
	}
}

func TestLodgeWithoutReasonIsError(t *testing.T) {
	for _, args := range [][]string{{verbLodge}, {verbLodge, flagKey, "k"}, {verbLodge, "  "}} {
		te := newEnv(t)
		if code := Main(&te.env, "blueslip", args, strings.NewReader(""), &bytes.Buffer{}); code != 2 {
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
		{[]string{pushSpec}, `blueslip: did you mean: blueslip lodge "push the spec"`},
		{
			[]string{"deploy the site", flagKey, reasonDeploy},
			`blueslip: did you mean: blueslip lodge "deploy the site" --key deploy`,
		},
		{[]string{"lodg", "x"}, ""},
		{[]string{}, ""},
	} {
		te := newEnv(t)
		Main(&te.env, "blueslip", c.args, strings.NewReader(""), &bytes.Buffer{})
		got := strings.Contains(te.err.String(), "did you mean")
		if c.hint == "" && got || c.hint != "" && !strings.Contains(te.err.String(), c.hint) {
			t.Errorf("%q: stderr %q", c.args, te.err)
		}
	}
}

func TestReasonTTLIsCapped(t *testing.T) {
	te := newEnv(t)
	if code := Reason(&te.env, []string{reasonDeploy, "--ttl", "24h"}); code != 0 {
		t.Fatalf("exit %d: %s", code, te.err)
	}
	r := te.match(t, te.repo, "", "")
	if r == nil || !r.Expires.Equal(te.now.Add(10*time.Minute)) {
		t.Fatalf("got %+v", r)
	}
	if !strings.Contains(te.err.String(), "--ttl 24h0m0s is longer than reason_ttl_max; the slip lasts 10m0s") {
		t.Errorf("stderr %q", te.err)
	}
}
