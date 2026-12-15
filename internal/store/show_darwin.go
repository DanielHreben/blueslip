//go:build darwin

package store

import (
	"context"
	"fmt"
	"os"
	"os/exec"
)

// openLog opens a file in TextEdit; tests replace it.
//
//nolint:gochecknoglobals // a test seam: tests swap it so no editor opens
var openLog = func(path string) error {
	//nolint:gosec // G204: path is this store's own log file
	out, err := exec.CommandContext(context.Background(), "open", "-a", "TextEdit", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("open %s in TextEdit: %w: %s", path, err, out)
	}
	return nil
}

// Show opens the log in TextEdit, making an empty one first if nothing has
// been logged yet.
func (f *Files) Show() error {
	l, err := os.OpenFile(f.log, os.O_CREATE|os.O_WRONLY, fileMode)
	if err != nil {
		return fmt.Errorf("can't open %s: %w", f.log, err)
	}
	if err := l.Close(); err != nil {
		return fmt.Errorf("can't open %s: %w", f.log, err)
	}
	return openLog(f.log)
}
