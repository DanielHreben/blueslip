package store

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func newTestFiles(t *testing.T) *Files {
	t.Helper()
	dir := t.TempDir()
	reasons, log := filepath.Join(dir, "reasons"), filepath.Join(dir, "logs", "requests.jsonl")
	f, err := NewFiles(reasons, log)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

const (
	workKey = "work-key"
	github  = "github.com"
)

func realDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// t0 is the fixed clock the tests count from.
func t0Time() time.Time { return time.Date(2026, 11, 10, 14, 0, 0, 0, time.UTC) }

func TestPutAndMatch(t *testing.T) {
	t0 := t0Time()
	f := newTestFiles(t)
	dir := realDir(t)
	r := Reason{ID: "a1", Created: t0, Expires: t0.Add(2 * time.Minute), Text: "push", Folder: dir}
	if err := f.PutReason(r); err != nil {
		t.Fatal(err)
	}
	got, err := f.MatchReason(dir, workKey, github, t0.Add(time.Minute))
	if err != nil || got == nil || got.ID != "a1" || got.Text != "push" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestMatchExpired(t *testing.T) {
	t0 := t0Time()
	f := newTestFiles(t)
	reasons := f.reasons
	dir := realDir(t)
	mustPut(t, f, &Reason{ID: "old", Created: t0, Expires: t0.Add(time.Minute), Folder: dir})
	got, err := f.MatchReason(dir, "", "", t0.Add(2*time.Minute))
	if err != nil || got != nil {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(reasons, "old.json")); !os.IsNotExist(err) {
		t.Errorf("expired reason file still there: %v", err)
	}
}

func TestMatchKeyAndTarget(t *testing.T) {
	t0 := t0Time()
	f := newTestFiles(t)
	dir := realDir(t)
	mustPut(t, f, &Reason{ID: "k", Created: t0, Expires: t0.Add(time.Hour), Folder: dir, Key: workKey, Target: github})
	now := t0.Add(time.Minute)
	for _, c := range []struct {
		key, target string
		want        bool
	}{
		{workKey, github, true},
		{"other-key", github, false},
		{workKey, "server.example.com", false},
	} {
		got := mustMatch(t, f, dir, c.key, c.target, now)
		if (got != nil) != c.want {
			t.Errorf("%s/%s: match=%v want %v", c.key, c.target, got != nil, c.want)
		}
	}
}

func TestMatchReasonNormalisesFolders(t *testing.T) {
	t0 := t0Time()
	f := newTestFiles(t)
	dir := realDir(t)
	sub := filepath.Join(dir, "sub", "dir")
	mustMkdirAll(t, sub)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	mustPut(t, f, &Reason{ID: "n", Created: t0, Expires: t0.Add(time.Hour), Folder: dir})
	got, err := f.MatchReason(filepath.Join(link, "sub", "dir"), "", "", t0)
	if err != nil || got == nil {
		t.Fatalf("subfolder through a symlink didn't match: %+v %v", got, err)
	}
	other := realDir(t)
	if got := mustMatch(t, f, other, "", "", t0); got != nil {
		t.Error("unrelated folder matched")
	}
	// a sibling whose name starts with the same text is not inside
	sib := dir + "-sibling"
	mustMkdirAll(t, sib)
	t.Cleanup(func() {
		if err := os.RemoveAll(sib); err != nil {
			t.Error(err)
		}
	})
	if got := mustMatch(t, f, sib, "", "", t0); got != nil {
		t.Errorf("sibling %s matched %s", sib, dir)
	}
}

func TestMatchNewestWins(t *testing.T) {
	t0 := t0Time()
	f := newTestFiles(t)
	dir := realDir(t)
	mustPut(t, f, &Reason{ID: "older", Created: t0, Expires: t0.Add(time.Hour), Folder: dir})
	mustPut(t, f, &Reason{ID: "newer", Created: t0.Add(time.Second), Expires: t0.Add(time.Hour), Folder: dir})
	got := mustMatch(t, f, dir, "", "", t0.Add(time.Minute))
	if got == nil || got.ID != "newer" {
		t.Fatalf("got %+v", got)
	}
}

// writeConcurrently has goroutine g append 50 log entries and put 5 reasons.
func writeConcurrently(t *testing.T, f *Files, g int) {
	t.Helper()
	t0 := t0Time()
	for i := range 50 {
		e := Entry{ID: fmt.Sprintf("%d-%d", g, i), Command: strings.Repeat("x", 300), Outcome: "approved"}
		if err := f.Append(e); err != nil {
			t.Error(err)
		}
	}
	for i := range 5 {
		r := Reason{ID: fmt.Sprintf("r%d-%d", g, i), Created: t0, Expires: t0.Add(time.Hour), Folder: "/x"}
		if err := f.PutReason(r); err != nil {
			t.Error(err)
		}
	}
}

// countJSONLines returns how many lines the file holds, failing the test on any that isn't JSON.
func countJSONLines(t *testing.T, path string) int {
	t.Helper()
	fh := mustOpen(t, path)
	defer func() {
		if err := fh.Close(); err != nil {
			t.Error(err)
		}
	}()
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	n := 0
	for sc.Scan() {
		var e Entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatalf("line %d not JSON: %v", n+1, err)
		}
		n++
	}
	return n
}

func TestConcurrentAppendAndPut(t *testing.T) {
	f := newTestFiles(t)
	var wg sync.WaitGroup
	for g := range 20 {
		wg.Go(func() { writeConcurrently(t, f, g) })
	}
	wg.Wait()
	if n := countJSONLines(t, f.log); n != 1000 {
		t.Errorf("%d lines, want 1000", n)
	}
	files, err := filepath.Glob(filepath.Join(f.reasons, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 100 {
		t.Errorf("%d reason files, want 100", len(files))
	}
}

func TestEntriesSince(t *testing.T) {
	t0 := t0Time()
	f := newTestFiles(t)
	for i := range 3 {
		mustAppend(t, f, &Entry{Time: t0.Add(time.Duration(i) * time.Hour), ID: strconv.Itoa(i)})
	}
	got, err := f.Entries(t0.Add(time.Hour))
	if err != nil || len(got) != 2 || got[0].ID != "1" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestNewFilesUnwritable(t *testing.T) {
	dir := t.TempDir()
	mustChmod(t, dir, 0o500)
	t.Cleanup(func() { mustChmod(t, dir, 0o700) })
	_, err := NewFiles(filepath.Join(dir, "reasons"), filepath.Join(dir, "log.jsonl"))
	if err == nil || !strings.Contains(err.Error(), dir) {
		t.Fatalf("err = %v", err)
	}
}

func TestAppendRotates(t *testing.T) {
	f := newTestFiles(t)
	log := f.log
	f.MaxLogBytes = 2000
	for i := range 50 {
		mustAppend(t, f, &Entry{ID: strconv.Itoa(i), Command: strings.Repeat("x", 100)})
	}
	fi, err := os.Stat(log)
	if err != nil || fi.Size() > 2000+400 {
		t.Fatalf("log not rotated: %v %v", fi.Size(), err)
	}
	mustStat(t, log+".1")
	all, err := f.Entries(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 || all[len(all)-1].ID != "49" {
		t.Fatalf("entries after rotation: %d", len(all))
	}
}

func TestAppendRotatesAtTheLimit(t *testing.T) {
	f := newTestFiles(t)
	mustAppend(t, f, &Entry{ID: "0"})
	f.MaxLogBytes = mustStat(t, f.log).Size()
	mustAppend(t, f, &Entry{ID: "1"})
	if old, err := readEntries(f.log+".1", time.Time{}); err != nil || len(old) != 1 || old[0].ID != "0" {
		t.Fatalf("rotated log %+v, %v", old, err)
	}
}

func TestAppendNoLimit(t *testing.T) {
	f := newTestFiles(t)
	f.MaxLogBytes = 0
	mustAppend(t, f, &Entry{ID: "0"})
	mustAppend(t, f, &Entry{ID: "1"})
	if _, err := os.Stat(f.log + ".1"); !os.IsNotExist(err) {
		t.Fatalf("rotated without a limit: %v", err)
	}
}

func TestIsReasonFile(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.json", ".a.json.tmp", ".b.json", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"folder.json", "folder"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		if isReasonFile(e) {
			got = append(got, e.Name())
		}
	}
	if strings.Join(got, ",") != "a.json" {
		t.Fatalf("got %q", got)
	}
}

func TestNewFilesWritesNothing(t *testing.T) {
	dir := t.TempDir()
	reasons, logDir := filepath.Join(dir, "reasons"), filepath.Join(dir, "logs")
	mustMkdirAll(t, reasons)
	mustMkdirAll(t, logDir)
	before := time.Now().Add(-time.Second)
	for _, d := range []string{reasons, logDir} {
		if err := os.Chtimes(d, before, before); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := NewFiles(reasons, filepath.Join(logDir, "requests.jsonl")); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{reasons, logDir} {
		fi := mustStat(t, d)
		if fi.ModTime().After(before.Add(500 * time.Millisecond)) {
			t.Errorf("%s was written to (mtime changed)", d)
		}
	}
}
