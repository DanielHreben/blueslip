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

// Files keeps one JSON file per reason and the log as JSON lines.
type Files struct {
	reasons, log string
	// MaxLogBytes: past this size the log moves to <log>.1 (one old file kept).
	MaxLogBytes int64
}

var _ Store = (*Files)(nil)

// NewFiles creates the folders if needed and checks both can be written.
func NewFiles(reasonsDir, logPath string) (*Files, error) {
	for _, d := range []string{reasonsDir, filepath.Dir(logPath)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, fmt.Errorf("can't create %s: %w", d, err)
		}
		if err := unix.Access(d, unix.W_OK); err != nil { // checks without writing
			return nil, fmt.Errorf("can't write in %s: %w", d, err)
		}
	}
	return &Files{reasons: reasonsDir, log: logPath, MaxLogBytes: 10 << 20}, nil
}

// PutReason writes the reason atomically (temp file, then rename).
func (f *Files) PutReason(r Reason) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(f.reasons, ".tmp-*")
	if err != nil {
		return fmt.Errorf("can't write in %s: %w", f.reasons, err)
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(f.reasons, r.ID+".json"))
}

func canon(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

func inside(folder, base string) bool {
	return folder == base || strings.HasPrefix(folder, base+string(filepath.Separator)) || base == string(filepath.Separator)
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
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := filepath.Join(f.reasons, e.Name())
		b, err := os.ReadFile(p)
		if err != nil {
			continue // removed by another process meanwhile
		}
		var r Reason
		if json.Unmarshal(b, &r) != nil {
			continue
		}
		if !now.Before(r.Expires) {
			os.Remove(p)
			continue
		}
		if !inside(folder, canon(r.Folder)) {
			continue
		}
		if (r.Key != "" && r.Key != key) || (r.Target != "" && r.Target != target) {
			continue
		}
		if best == nil || r.Created.After(best.Created) {
			rr := r
			best = &rr
		}
	}
	return best, nil
}

// Append writes one line with a single write on an O_APPEND file.
func (f *Files) Append(e Entry) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if fi, err := os.Stat(f.log); err == nil && f.MaxLogBytes > 0 && fi.Size() >= f.MaxLogBytes {
		os.Rename(f.log, f.log+".1") // another writer may win the race; either way one rename happens
	}
	fh, err := os.OpenFile(f.log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("can't write %s: %w", f.log, err)
	}
	_, werr := fh.Write(append(b, '\n'))
	cerr := fh.Close()
	return errors.Join(werr, cerr)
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

func readEntries(path string, since time.Time) ([]Entry, error) {
	fh, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("can't read %s: %w", path, err)
	}
	defer fh.Close()
	var out []Entry
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		if !e.Time.Before(since) {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}
