package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	recordDirMode  fs.FileMode = 0o700
	recordFileMode fs.FileMode = 0o600
)

// LoadRecords reads install's record of changes; a missing file is none.
func LoadRecords(path string) ([]Record, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: Blue Slip's own record
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("can't read %s: %w", path, err)
	}
	var recs []Record
	if err := json.Unmarshal(b, &recs); err != nil {
		return nil, fmt.Errorf("%s isn't a record Blue Slip can read: %w", path, err)
	}
	return recs, nil
}

// SaveRecords writes the record of changes, replacing the old one in one step.
func SaveRecords(path string, recs []Record) error {
	b, err := json.MarshalIndent(recs, "", "  ")
	if err != nil {
		return fmt.Errorf("can't encode the record: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), recordDirMode); err != nil {
		return fmt.Errorf("can't create %s: %w", filepath.Dir(path), err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), recordFileMode); err != nil {
		return fmt.Errorf("can't write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("can't write %s: %w", path, err)
	}
	return nil
}

// Add appends r, replacing an earlier record of the same change. A git
// setting keeps the value it had before Blue Slip first set it.
func Add(recs []Record, r Record) []Record {
	out := recs[:0:0]
	for _, old := range recs {
		if old.Kind != r.Kind || old.Target != r.Target {
			out = append(out, old)
			continue
		}
		if r.Kind == KindGit && r.Previous != nil && *r.Previous == old.Value {
			r.Previous = old.Previous // the value it replaced was Blue Slip's own
		}
	}
	return append(out, r)
}

// Find is the record of the change of kind to target, if there is one.
func Find(recs []Record, kind, target string) (Record, bool) {
	for _, r := range recs {
		if r.Kind == kind && r.Target == target {
			return r, true
		}
	}
	return Record{}, false
}
