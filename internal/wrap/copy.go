package wrap

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/DanielHreben/blueslip/internal/runner"
)

// copyValueFlags lists the options that take a value, per program (scp(1),
// sftp(1) synopses): -B, -R and -s take one in sftp but not in scp.
func copyValueFlags(name string) string {
	switch name {
	case "scp":
		return "cDFiJlPoSX"
	case "sftp":
		return "BbcDFiJlPoRSsX"
	default:
		return ""
	}
}

// ownProgram says whether scp/sftp args choose their own ssh with -S. Options
// end at the first operand: macOS's scp and sftp use BSD getopt, which
// doesn't reorder arguments.
func ownProgram(name string, args []string) bool {
	valueFlags := copyValueFlags(name)
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" || !strings.HasPrefix(a, "-") || a == "-" {
			return false // operands from here on
		}
		for j := 1; j < len(a); j++ {
			c := a[j]
			if c == 'S' {
				return true
			}
			if strings.IndexByte(valueFlags, c) >= 0 {
				if j == len(a)-1 {
					i++ // the value is the next arg
				}
				break
			}
		}
	}
	return false
}

// selfAs finds name on PATH as a link to blueslip (the wrapper reached by name).
func selfAs(env *Env, name string) (string, error) {
	self, err := os.Stat(env.Self)
	if err != nil {
		return "", fmt.Errorf("can't read blueslip itself: %w", err)
	}
	for _, dir := range filepath.SplitList(env.Getenv("PATH")) {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && os.SameFile(fi, self) {
			return p, nil
		}
	}
	return "", fmt.Errorf("no %s link to blueslip on PATH", name)
}

// Copy wraps scp and sftp. They start ssh by its full path, past the ssh
// wrapper, so Copy runs the real one with -S pointing at the wrapper; the
// gate and the log are the ssh wrapper's.
func Copy(env *Env, name string, args []string) int {
	if err := guard(env); err != nil {
		return faultExit(env, err)
	}
	realPath, err := realBinary(env, "", name)
	if err != nil {
		return faultExit(env, err)
	}
	if ownProgram(name, args) {
		return faultExit(env, fmt.Errorf("%s -S chooses another ssh, past blueslip; drop -S", name))
	}
	ssh, err := selfAs(env, "ssh")
	if err != nil {
		return faultExit(env, err)
	}
	// The ssh wrapper is reached again on purpose, so no depth mark here.
	base := env.Env
	if base == nil {
		base = os.Environ()
	}
	res, err := runner.Run(context.Background(), realPath, append([]string{"-S", ssh}, args...), base, env.Stdio, 0, nil)
	if err != nil {
		return faultExit(env, fmt.Errorf("can't run %s: %w", realPath, err))
	}
	return res.Exit
}
