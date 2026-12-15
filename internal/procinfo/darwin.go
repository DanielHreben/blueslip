//go:build darwin

package procinfo

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

type darwin struct {
	kinfo func(pid int) (*unix.KinfoProc, error) // tests replace it
}

// New returns the macOS implementation.
func New() Info { return darwin{kinfo: kinfoProc} }

// kinfoProc reads the kernel's record of process pid.
func kinfoProc(pid int) (*unix.KinfoProc, error) {
	return unix.SysctlKinfoProc("kern.proc.pid", pid) //nolint:wrapcheck // Ancestors wraps it with the pid
}

func (d darwin) Ancestors(pid int) ([]Proc, error) {
	var out []Proc
	seen := map[int]bool{}
	for pid > 0 && !seen[pid] {
		seen[pid] = true
		kp, err := d.kinfo(pid)
		if err != nil {
			if len(out) == 0 {
				return nil, fmt.Errorf("process %d: %w", pid, err)
			}
			break
		}
		comm := kp.Proc.P_comm[:]
		if i := bytes.IndexByte(comm, 0); i >= 0 {
			comm = comm[:i]
		}
		out = append(out, Proc{PID: pid, Name: string(comm), Args: args(pid)})
		if pid == 1 {
			break
		}
		pid = int(kp.Eproc.Ppid)
	}
	return out, nil
}

// args reads the arguments of process pid; none when they can't be read.
func args(pid int) []string {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return nil
	}
	return parseArgs(raw)
}

// parseArgs parses kern.procargs2: argc, the exec path, padding, then argv.
func parseArgs(raw []byte) []string {
	const argcSize = 4 // argc is a 32-bit int
	if len(raw) < argcSize {
		return nil
	}
	argc := int(binary.LittleEndian.Uint32(raw[:argcSize]))
	rest := raw[argcSize:]
	i := bytes.IndexByte(rest, 0)
	if i < 0 {
		return nil
	}
	rest = rest[i:]
	for len(rest) > 0 && rest[0] == 0 {
		rest = rest[1:]
	}
	var out []string
	for len(out) < argc && len(rest) > 0 {
		j := bytes.IndexByte(rest, 0)
		if j < 0 {
			out = append(out, string(rest))
			break
		}
		out = append(out, string(rest[:j]))
		rest = rest[j+1:]
	}
	return out
}

func (darwin) HasTTY() bool { return canOpen("/dev/tty") }

// canOpen reports whether the file at path can be opened for reading.
func canOpen(path string) bool {
	f, err := os.Open(path) //nolint:gosec // G304: the caller names a fixed device
	if err != nil {
		return false
	}
	f.Close() //nolint:errcheck,gosec,revive // the file was only opened to prove it can be
	return true
}
