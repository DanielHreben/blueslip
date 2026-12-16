// Command blueslip wraps ssh and git's SSH signing: it checks that a reason was
// recorded, posts a notice, runs the real program and logs the request.
package main

import (
	"os"
	"path/filepath"

	"github.com/DanielHreben/blueslip/internal/cli"
	"github.com/DanielHreben/blueslip/internal/wrap"
)

var version = "0.5.0"

func main() {
	env := wrap.NewEnv(version)
	switch filepath.Base(os.Args[0]) {
	case "blueslip-sign":
		os.Exit(wrap.Sign(&env, os.Args[1:]))
	case "ssh":
		os.Exit(wrap.SSH(&env, os.Args[1:]))
	case "scp", "sftp":
		os.Exit(wrap.Copy(&env, filepath.Base(os.Args[0]), os.Args[1:]))
	default:
	}
	os.Exit(cli.Main(&env, os.Args[0], os.Args[1:], os.Stdin, os.Stdout))
}
