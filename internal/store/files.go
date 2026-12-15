package store

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	dirMode            = 0o700
	fileMode           = 0o600
	defaultMaxLogBytes = 10 << 20 // 10 MiB
	scanStartBytes     = 64 * 1024
	scanMaxLineBytes   = 4 << 20 // 4 MiB: the longest log line readEntries accepts
)

// Files keeps one JSON file per reason and the log as JSON lines.
type Files struct {
	reasons, log string
	// MaxLogBytes: past this size the log moves to <log>.1 (one old file kept).
	MaxLogBytes int64
}

var _ Store = (*Files)(nil)

// discard drops the error of a best-effort step (a cleanup whose failure changes nothing).
func discard(error) {}

// NewFiles creates the folders if needed and checks both can be written.
func NewFiles(reasonsDir, logPath string) (*Files, error) {
	for _, d := range []string{reasonsDir, filepath.Dir(logPath)} {
		if err := os.MkdirAll(d, dirMode); err != nil {
			return nil, fmt.Errorf("can't create %s: %w", d, err)
		}
		if err := unix.Access(d, unix.W_OK); err != nil { // checks without writing
			return nil, fmt.Errorf("can't write in %s: %w", d, err)
		}
	}
	return &Files{reasons: reasonsDir, log: logPath, MaxLogBytes: defaultMaxLogBytes}, nil
}

// PutReason writes the reason atomically (temp file, then rename).
//
//nolint:gocritic // hugeParam: the method implements Store.PutReason, whose signature other packages use
func (f *Files) PutReason(r Reason) error {
	b, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("can't encode reason %s: %w", r.ID, err)
	}
	tmp, err := os.CreateTemp(f.reasons, ".tmp-*")
	if err != nil {
		return fmt.Errorf("can't write in %s: %w", f.reasons, err)
	}
	if _, err := tmp.Write(b); err != nil {
		discard(tmp.Close())
		discard(os.Remove(tmp.Name()))
		return fmt.Errorf("can't write %s: %w", tmp.Name(), err)
	}
	if err := tmp.Close(); err != nil {
		discard(os.Remove(tmp.Name()))
		return fmt.Errorf("can't write %s: %w", tmp.Name(), err)
	}
	dest := filepath.Join(f.reasons, r.ID+".json")
	if err := os.Rename(tmp.Name(), dest); err != nil {
		return fmt.Errorf("can't write %s: %w", dest, err)
	}
	return nil
}

func canon(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

func inside(folder, base string) bool {
	sep := string(filepath.Separator)
	return folder == base || strings.HasPrefix(folder, base+sep) || base == sep
}

// isReasonFile says whether a directory entry is a finished reason file (not a folder or a temp file).
func isReasonFile(e os.DirEntry) bool {
	return !e.IsDir() && strings.HasSuffix(e.Name(), ".json") && !strings.HasPrefix(e.Name(), ".")
}

// readReason loads one reason file; the bool is false when it's gone or isn't valid JSON.
func readReason(p string) (*Reason, bool) {
	b, err := os.ReadFile(p) //nolint:gosec // G304: p is a file listed from the store's own reasons folder
	if err != nil {
		return nil, false // removed by another process meanwhile
	}
	var r Reason
	if json.Unmarshal(b, &r) != nil {
		return nil, false
	}
	return &r, true
}

// applies says whether r covers folder (already canonical), key and target.
func (r *Reason) applies(folder, key, target string) bool {
	if !inside(folder, canon(r.Folder)) {
		return false
	}
	return (r.Key == "" || r.Key == key) && (r.Target == "" || r.Target == target)
}

// MatchReason scans the reasons; expired files it finds are deleted.
func (f *Files) MatchReason(folder, key, target string, now time.Time) (*Reason, error) {
	entries, err := os.ReadDir(f.reasons)
	if err != nil {
		return nil, fmt.Errorf("can't read %s: %w", f.reasons, err)
	}
	folder = canon(folder)
	var best *Reason
	for _, e := range entries {
		if !isReasonFile(e) {
			continue
		}
		p := filepath.Join(f.reasons, e.Name())
		r, ok := readReason(p)
		if !ok {
			continue
		}
		if !now.Before(r.Expires) {
			discard(os.Remove(p))
			continue
		}
		if r.applies(folder, key, target) && (best == nil || r.Created.After(best.Created)) {
			best = r
		}
	}
	return best, nil
}

// Append writes one line with a single write on an O_APPEND file.
//
//nolint:gocritic // hugeParam: the method implements Store.Append, whose signature other packages use
func (f *Files) Append(e Entry) error {
	b, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("can't encode log entry %s: %w", e.ID, err)
	}
	f.rotateIfLarge()
	const flags = os.O_APPEND | os.O_CREATE | os.O_WRONLY
	fh, err := os.OpenFile(f.log, flags, fileMode)
	if err != nil {
		return fmt.Errorf("can't write %s: %w", f.log, err)
	}
	_, werr := fh.Write(append(b, '\n'))
	cerr := fh.Close()
	if err := errors.Join(werr, cerr); err != nil {
		return fmt.Errorf("can't write %s: %w", f.log, err)
	}
	return nil
}

// Entries returns the log entries at or after since, oldest first, from the
// rotated file and the current one.
func (f *Files) Entries(since time.Time) ([]Entry, error) {
	old, err := readEntries(f.log+".1", since)
	if err != nil {
		return nil, err
	}
	cur, err := readEntries(f.log, since)
	return append(old, cur...), err
}

// rotateIfLarge moves the log to <log>.1 once it has grown past MaxLogBytes.
func (f *Files) rotateIfLarge() {
	fi, err := os.Stat(f.log)
	if err == nil && f.MaxLogBytes > 0 && fi.Size() >= f.MaxLogBytes {
		discard(os.Rename(f.log, f.log+".1")) // another writer may win the race; either way one rename happens
	}
}

func readEntries(path string, since time.Time) ([]Entry, error) {
	fh, err := os.Open(path) //nolint:gosec // G304: the owner's own log path
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("can't read %s: %w", path, err)
	}
	defer func() { discard(fh.Close()) }() // read-only: a failed close loses nothing
	var out []Entry
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, scanStartBytes), scanMaxLineBytes)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		if !e.Time.Before(since) {
			out = append(out, e)
		}
	}
	if err := sc.Err(); err != nil {
		return out, fmt.Errorf("can't read %s: %w", path, err)
	}
	return out, nil
}
