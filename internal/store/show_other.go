//go:build !darwin

package store

import "fmt"

// Show isn't written for this platform yet: it names the file instead.
func (f *Files) Show() error {
	return fmt.Errorf("showing the log isn't supported on this platform yet; it's %s", f.log)
}
