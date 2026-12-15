// Command blueslip-notify is the binary inside BlueSlip.app. blueslip launches
// it to post a notification; macOS launches it again when the owner clicks
// one, to show the log by running `<blueslip> log --show`.
//
//	blueslip-notify post <title> <subtitle> <body> <blueslip>
//	blueslip-notify check      prints authorized, denied or not-determined
//	blueslip-notify            (launched by macOS) handles a click
package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework AppKit -framework UserNotifications
void bnPost(const char *title, const char *subtitle, const char *body, const char *blueslip);
void bnCheck(void);
void bnRespond(void);
// Implemented in notify_darwin.m.
*/
import "C"

import (
	"fmt"
	"os"
)

// usageExit is the exit status for a bad command line.
const usageExit = 2

func main() {
	args := os.Args[1:]
	switch {
	case len(args) == 5 && args[0] == "post":
		C.bnPost(C.CString(args[1]), C.CString(args[2]), C.CString(args[3]), C.CString(args[4]))
	case len(args) == 1 && args[0] == "check":
		C.bnCheck()
	case len(args) == 0:
		C.bnRespond()
	default:
		fmt.Fprintln(os.Stderr, "usage: blueslip-notify post <title> <subtitle> <body> <blueslip> | check")
		os.Exit(usageExit)
	}
}
