//go:build darwin

package procinfo

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

type darwin struct{}

// New returns the macOS implementation.
func New() Info { return darwin{} }

func (darwin) Ancestors(pid int) ([]Proc, error) {
	var out []Proc
	seen := map[int]bool{}
	for pid > 0 && !seen[pid] {
		seen[pid] = true
		kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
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

// args parses kern.procargs2: argc, the exec path, padding, then argv.
func args(pid int) []string {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(raw) < 4 {
		return nil
	}
	argc := int(binary.LittleEndian.Uint32(raw[:4]))
	rest := raw[4:]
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

func (darwin) HasTTY() bool {
	f, err := os.Open("/dev/tty")
	if err != nil {
		return false
	}
	f.Close() //nolint:errcheck,gosec,revive // the file was only opened to prove a terminal exists
	return true
}
