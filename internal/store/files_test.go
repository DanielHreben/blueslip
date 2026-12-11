package store

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func newFiles(t *testing.T) (*Files, string, string) {
	t.Helper()
	dir := t.TempDir()
	reasons, log := filepath.Join(dir, "reasons"), filepath.Join(dir, "logs", "requests.jsonl")
	f, err := NewFiles(reasons, log)
	if err != nil {
		t.Fatal(err)
	}
	return f, reasons, log
}

func realDir(t *testing.T) string {
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

var t0 = time.Date(2026, 11, 10, 14, 0, 0, 0, time.UTC)

func TestPutAndMatch(t *testing.T) {
	f, _, _ := newFiles(t)
	dir := realDir(t)
	r := Reason{ID: "a1", Created: t0, Expires: t0.Add(2 * time.Minute), Text: "push", Folder: dir}
	if err := f.PutReason(r); err != nil {
		t.Fatal(err)
	}
	got, err := f.MatchReason(dir, "work-key", "github.com", t0.Add(time.Minute))
	if err != nil || got == nil || got.ID != "a1" || got.Text != "push" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestMatchExpired(t *testing.T) {
	f, reasons, _ := newFiles(t)
	dir := realDir(t)
	f.PutReason(Reason{ID: "old", Created: t0, Expires: t0.Add(time.Minute), Folder: dir})
	got, err := f.MatchReason(dir, "", "", t0.Add(2*time.Minute))
	if err != nil || got != nil {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(reasons, "old.json")); !os.IsNotExist(err) {
		t.Errorf("expired reason file still there: %v", err)
	}
}

func TestMatchKeyAndTarget(t *testing.T) {
	f, _, _ := newFiles(t)
	dir := realDir(t)
	f.PutReason(Reason{ID: "k", Created: t0, Expires: t0.Add(time.Hour), Folder: dir, Key: "work-key", Target: "github.com"})
	now := t0.Add(time.Minute)
	for _, c := range []struct {
		key, target string
		want        bool
	}{
		{"work-key", "github.com", true},
		{"other-key", "github.com", false},
		{"work-key", "server.example.com", false},
	} {
		got, _ := f.MatchReason(dir, c.key, c.target, now)
		if (got != nil) != c.want {
			t.Errorf("%s/%s: match=%v want %v", c.key, c.target, got != nil, c.want)
		}
	}
}

func TestMatchReasonNormalisesFolders(t *testing.T) {
	f, _, _ := newFiles(t)
	dir := realDir(t)
	sub := filepath.Join(dir, "sub", "dir")
	os.MkdirAll(sub, 0o755)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	f.PutReason(Reason{ID: "n", Created: t0, Expires: t0.Add(time.Hour), Folder: dir})
	got, err := f.MatchReason(filepath.Join(link, "sub", "dir"), "", "", t0)
	if err != nil || got == nil {
		t.Fatalf("subfolder through a symlink didn't match: %+v %v", got, err)
	}
	other := realDir(t)
	if got, _ := f.MatchReason(other, "", "", t0); got != nil {
		t.Errorf("unrelated folder matched")
	}
	// a sibling whose name starts with the same text is not inside
	sib := dir + "-sibling"
	os.MkdirAll(sib, 0o755)
	t.Cleanup(func() { os.RemoveAll(sib) })
	if got, _ := f.MatchReason(sib, "", "", t0); got != nil {
		t.Errorf("sibling %s matched %s", sib, dir)
	}
}

func TestMatchNewestWins(t *testing.T) {
	f, _, _ := newFiles(t)
	dir := realDir(t)
	f.PutReason(Reason{ID: "older", Created: t0, Expires: t0.Add(time.Hour), Folder: dir})
	f.PutReason(Reason{ID: "newer", Created: t0.Add(time.Second), Expires: t0.Add(time.Hour), Folder: dir})
	got, _ := f.MatchReason(dir, "", "", t0.Add(time.Minute))
	if got == nil || got.ID != "newer" {
		t.Fatalf("got %+v", got)
	}
}

func TestConcurrentAppendAndPut(t *testing.T) {
	f, reasons, log := newFiles(t)
	var wg sync.WaitGroup
	for g := 0; g < 20; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				if err := f.Append(Entry{ID: fmt.Sprintf("%d-%d", g, i), Command: strings.Repeat("x", 300), Outcome: "approved"}); err != nil {
					t.Error(err)
				}
			}
			for i := 0; i < 5; i++ {
				if err := f.PutReason(Reason{ID: fmt.Sprintf("r%d-%d", g, i), Created: t0, Expires: t0.Add(time.Hour), Folder: "/x"}); err != nil {
					t.Error(err)
				}
			}
		}(g)
	}
	wg.Wait()
	fh, _ := os.Open(log)
	defer fh.Close()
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
	if n != 1000 {
		t.Errorf("%d lines, want 1000", n)
	}
	files, _ := filepath.Glob(filepath.Join(reasons, "*.json"))
	if len(files) != 100 {
		t.Errorf("%d reason files, want 100", len(files))
	}
}

func TestEntriesSince(t *testing.T) {
	f, _, _ := newFiles(t)
	for i := 0; i < 3; i++ {
		f.Append(Entry{Time: t0.Add(time.Duration(i) * time.Hour), ID: fmt.Sprint(i)})
	}
	got, err := f.Entries(t0.Add(time.Hour))
	if err != nil || len(got) != 2 || got[0].ID != "1" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestNewFilesUnwritable(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0o500)
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	_, err := NewFiles(filepath.Join(dir, "reasons"), filepath.Join(dir, "log.jsonl"))
	if err == nil || !strings.Contains(err.Error(), dir) {
		t.Fatalf("err = %v", err)
	}
}

func TestAppendRotates(t *testing.T) {
	f, _, log := newFiles(t)
	f.MaxLogBytes = 2000
	for i := 0; i < 50; i++ {
		f.Append(Entry{ID: fmt.Sprint(i), Command: strings.Repeat("x", 100)})
	}
	fi, err := os.Stat(log)
	if err != nil || fi.Size() > 2000+400 {
		t.Fatalf("log not rotated: %v %v", fi.Size(), err)
	}
	if _, err := os.Stat(log + ".1"); err != nil {
		t.Fatalf("no rotated file: %v", err)
	}
	all, _ := f.Entries(time.Time{})
	if len(all) == 0 || all[len(all)-1].ID != "49" {
		t.Fatalf("entries after rotation: %d", len(all))
	}
}

func TestNewFilesWritesNothing(t *testing.T) {
	dir := t.TempDir()
	reasons, logDir := filepath.Join(dir, "reasons"), filepath.Join(dir, "logs")
	os.MkdirAll(reasons, 0o700)
	os.MkdirAll(logDir, 0o700)
	before := time.Now().Add(-time.Second)
	for _, d := range []string{reasons, logDir} {
		os.Chtimes(d, before, before)
	}
	if _, err := NewFiles(reasons, filepath.Join(logDir, "requests.jsonl")); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{reasons, logDir} {
		fi, _ := os.Stat(d)
		if fi.ModTime().After(before.Add(500 * time.Millisecond)) {
			t.Errorf("%s was written to (mtime changed)", d)
		}
	}
}
