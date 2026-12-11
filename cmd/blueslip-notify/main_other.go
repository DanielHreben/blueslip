//go:build !darwin

// Command blueslip-notify posts Blue Slip's notifications on macOS only.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "blueslip-notify: macOS only")
	os.Exit(2)
}
