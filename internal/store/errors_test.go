package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// goodID is the slip that should match.
const goodID = "good"

// farFuture is past the last year JSON times can hold.
func farFuture() time.Time { return time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) }

// lock sets a folder's mode until the test ends.
func lock(t *testing.T, dir string, mode os.FileMode) {
	t.Helper()
	mustChmod(t, dir, mode)
	t.Cleanup(func() { mustChmod(t, dir, 0o700) })
}

func TestNewFilesFolderNotWritable(t *testing.T) {
	dir := t.TempDir()
	reasons := filepath.Join(dir, "reasons")
	mustMkdirAll(t, reasons)
	lock(t, reasons, 0o500)
	_, err := NewFiles(reasons, filepath.Join(dir, "log.jsonl"))
	wantErr(t, err, "can't write in "+reasons)
}

func TestPutReasonFails(t *testing.T) {
	t0 := t0Time()
	f := newTestFiles(t)
	wantErr(t, f.PutReason(Reason{ID: "far", Created: farFuture()}), "can't encode reason far")
	mustMkdirAll(t, filepath.Join(f.reasons, "taken.json")) // a folder where the file goes
	wantErr(t, f.PutReason(Reason{ID: "taken", Created: t0}), "can't write "+filepath.Join(f.reasons, "taken.json"))
	lock(t, f.reasons, 0o500)
	wantErr(t, f.PutReason(Reason{ID: "locked", Created: t0}), "can't write in "+f.reasons)
}

func TestPutReasonFullDisk(t *testing.T) {
	f := newTestFiles(t)
	fullDisk(t)
	wantErr(t, f.PutReason(Reason{ID: "big", Text: strings.Repeat("x", 2*diskLimit)}), "can't write")
	entries, err := os.ReadDir(f.reasons)
	if err != nil || len(entries) != 0 {
		t.Errorf("left files behind: %v %v", entries, err)
	}
}

func TestMatchReasonSkipsOddFiles(t *testing.T) {
	t0 := t0Time()
	f := newTestFiles(t)
	dir := realDir(t)
	mustPut(t, f, &Reason{ID: goodID, Created: t0, Expires: t0.Add(time.Hour), Folder: dir})
	mustMkdirAll(t, filepath.Join(f.reasons, "folder.json"))
	for name, body := range map[string]string{".tmp-1": "{}", "bad.json": "not json"} {
		if err := os.WriteFile(filepath.Join(f.reasons, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "gone"), filepath.Join(f.reasons, "gone.json")); err != nil {
		t.Fatal(err)
	}
	// a folder not made yet still matches the slip for the folder around it
	got := mustMatch(t, f, filepath.Join(dir, "not-made-yet"), "", "", t0)
	if got == nil || got.ID != goodID {
		t.Fatalf("got %+v", got)
	}
}

func TestMatchReasonWithoutFolder(t *testing.T) {
	f := newTestFiles(t)
	if err := os.Remove(f.reasons); err != nil {
		t.Fatal(err)
	}
	_, err := f.MatchReason(realDir(t), "", "", t0Time())
	wantErr(t, err, "can't read "+f.reasons)
}

func TestAppendFails(t *testing.T) {
	f := newTestFiles(t)
	wantErr(t, f.Append(Entry{ID: "far", Time: farFuture()}), "can't encode log entry far")
	mustMkdirAll(t, f.log) // a folder where the log goes
	wantErr(t, f.Append(Entry{ID: "folder"}), "can't write "+f.log)
}

func TestAppendFullDisk(t *testing.T) {
	f := newTestFiles(t)
	fullDisk(t)
	wantErr(t, f.Append(Entry{ID: "big", Command: strings.Repeat("x", 2*diskLimit)}), "can't write "+f.log)
}

func TestEntriesSkipsBadLines(t *testing.T) {
	t0 := t0Time()
	f := newTestFiles(t)
	if err := os.WriteFile(f.log, []byte("not json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustAppend(t, f, &Entry{ID: goodID, Time: t0})
	got, err := f.Entries(t0)
	if err != nil || len(got) != 1 || got[0].ID != goodID {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestEntriesFails(t *testing.T) {
	f := newTestFiles(t)
	old := f.log + ".1"
	mustMkdirAll(t, old) // opens, but can't be read as lines
	_, readErr := f.Entries(time.Time{})
	wantErr(t, readErr, "can't read "+old)
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, nil, 0o200); err != nil { // can't be opened for reading
		t.Fatal(err)
	}
	_, openErr := f.Entries(time.Time{})
	wantErr(t, openErr, "can't read "+old)
}
