package cli

import (
	"bytes"
	"os"
	"path/filepath"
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
	code := Reason(&te.env, []string{reasonDeploy, flagKey, keyName, "--to", "server.example.com", flagTTL, "5m"})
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
	args := []string{verbLodge, verbDoctor}
	if code := Main(&te.env, "blueslip", args, strings.NewReader(""), &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit %d: %s", code, te.err)
	}
	if r := te.match(t, te.repo, "", ""); r == nil || r.Text != verbDoctor {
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
	if code := Reason(&te.env, []string{reasonDeploy, flagTTL, "24h"}); code != 0 {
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

func TestMainRunsEachVerb(t *testing.T) {
	for _, c := range []struct {
		args       []string
		stdin      string
		code       int
		wantOutput string
	}{
		{[]string{verbDoctor}, "", exitFailed, "FAIL PATH"},
		{[]string{"install"}, "n\n", exitFailed, "nothing changed"},
		{[]string{"uninstall"}, "", exitFailed, "owner's own terminal"},
		{[]string{"hook"}, "", 0, "name the agent: " + claudeCodeArg},
		{[]string{"log"}, "", 0, ""},
		{[]string{"stats"}, "", 0, "prompts 0"},
		{[]string{verbMark}, "", exitUsage, ""},
		{[]string{verbMark, "a/b"}, "", exitFailed, `bad mark id "a/b"`},
	} {
		w := newSetup(t)
		var out bytes.Buffer
		w.env.Stderr = &out
		if code := Main(&w.env, "blueslip", c.args, strings.NewReader(c.stdin), &out); code != c.code {
			t.Errorf("%q: exit %d:\n%s", c.args, code, out.String())
		}
		if !strings.Contains(out.String(), c.wantOutput) {
			t.Errorf("%q: no %q in:\n%s", c.args, c.wantOutput, out.String())
		}
	}
}

func TestMarkMakesTheFile(t *testing.T) {
	te := newEnv(t)
	mustMkdirAll(t, te.env.Paths.Marks, 0o700)
	if code := Main(&te.env, "blueslip", []string{verbMark, "abc"}, strings.NewReader(""), &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit %d: %s", code, te.err)
	}
	if _, err := os.Stat(filepath.Join(te.env.Paths.Marks, "abc")); err != nil {
		t.Fatal(err)
	}
}

func TestNoVerbHintQuotesEachArg(t *testing.T) {
	te := newEnv(t)
	Main(&te.env, "blueslip", []string{"deploy the site", "to prod"}, strings.NewReader(""), &bytes.Buffer{})
	if want := `blueslip lodge "deploy the site" "to prod"`; !strings.Contains(te.err.String(), want) {
		t.Errorf("no %q in %q", want, te.err)
	}
}

func TestCanonOfMissingPath(t *testing.T) {
	dir := realTempDir(t)
	if got := canon(filepath.Join(dir, "missing", "..", "x")); got != filepath.Join(dir, "x") {
		t.Errorf("got %q", got)
	}
}

func TestReasonFailures(t *testing.T) {
	for _, c := range []struct {
		name    string
		args    []string
		breakIt func(te *testEnv)
		code    int
		want    string
	}{
		{"unknown flag", []string{reasonDeploy, "--bogus"}, nil, exitUsage, "flag provided but not defined"},
		{"zero ttl", []string{reasonDeploy, flagTTL, "0s"}, nil, exitUsage, "--ttl must be positive"},
		{"no store", []string{reasonDeploy}, func(te *testEnv) {
			te.env.Store, te.env.CfgErr = nil, errBroken
		}, exitSetupProblem, "setup problem: broken"},
		{"store fails", []string{reasonDeploy}, func(te *testEnv) {
			te.env.Store = failStore{}
		}, exitSetupProblem, "setup problem: broken"},
	} {
		te := newEnv(t)
		if c.breakIt != nil {
			c.breakIt(te)
		}
		if code := Reason(&te.env, c.args); code != c.code || !strings.Contains(te.err.String(), c.want) {
			t.Errorf("%s: exit %d: %q", c.name, code, te.err)
		}
	}
}

func TestReasonTTLAtTheCapIsKept(t *testing.T) {
	te := newEnv(t)
	if code := Reason(&te.env, []string{reasonDeploy, flagTTL, "10m"}); code != 0 {
		t.Fatalf("exit %d: %s", code, te.err)
	}
	if r := te.match(t, te.repo, "", ""); r == nil || !r.Expires.Equal(te.now.Add(10*time.Minute)) {
		t.Fatalf("got %+v", r)
	}
	if strings.Contains(te.err.String(), "longer than") {
		t.Errorf("stderr %q", te.err)
	}
}

// A git that answers but leaves a child holding its output open mustn't hold
// up the hook: after a short wait its answer is dropped and dir is used.
func TestFolderOfDoesNotWaitForGitsChildren(t *testing.T) {
	dir := realTempDir(t)
	bin := filepath.Join(dir, "bin")
	mustMkdirAll(t, bin, 0o755)
	mustWriteExecutable(t, filepath.Join(bin, "git"), "#!/bin/sh\necho /elsewhere\nsleep 3 &\n")
	t.Setenv(envPath, bin+string(os.PathListSeparator)+os.Getenv(envPath))
	if got := folderOf(dir); got != dir {
		t.Errorf("got %q", got)
	}
}
