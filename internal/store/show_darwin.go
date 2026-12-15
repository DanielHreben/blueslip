//go:build darwin

package store

import (
	"context"
	"fmt"
	"os"
	"os/exec"
)

// openCommand opens a file, named after it, in TextEdit; tests replace it.
//
//nolint:gochecknoglobals // a test seam: tests swap it so no editor opens
var openCommand = []string{"open", "-a", "TextEdit"}

// openLog opens a file in TextEdit.
func openLog(path string) error {
	args := append(append([]string{}, openCommand[1:]...), path)
	//nolint:gosec // G204: the command is fixed and path is this store's own log file
	out, err := exec.CommandContext(context.Background(), openCommand[0], args...).CombinedOutput()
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
	_ = l.Close() //nolint:errcheck // nothing was written: a failed close loses nothing
	return openLog(f.log)
}
