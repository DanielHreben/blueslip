//go:build !darwin

// Command blueslip-notify posts Blue Slip's notifications on macOS only.
package main

import (
	"fmt"
	"os"
)

// unsupportedExit is the exit code on a platform without notifications.
const unsupportedExit = 2

func main() {
	fmt.Fprintln(os.Stderr, "blueslip-notify: macOS only")
	os.Exit(unsupportedExit)
}
