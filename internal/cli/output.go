package cli

import (
	"fmt"
	"io"
)

// Exit codes shared by the commands.
const (
	exitFailed       = 1
	exitUsage        = 2
	exitSetupProblem = 83
)

// flagYesArg answers yes to every question install and uninstall ask.
const flagYesArg = "--yes"

// outf writes a message to the owner or an agent. A failed write can only mean
// nobody is reading, and then there's nothing useful left to do.
func outf(w io.Writer, format string, args ...any) {
	if _, err := fmt.Fprintf(w, format, args...); err != nil {
		return
	}
}

// outln is outf for fmt.Fprintln's layout: operands spaced, a newline at the end.
func outln(w io.Writer, args ...any) {
	if _, err := fmt.Fprintln(w, args...); err != nil {
		return
	}
}
