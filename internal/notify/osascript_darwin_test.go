//go:build darwin

package notify

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAppleScriptQuotes(t *testing.T) {
	got := appleScript(Notification{Title: `a "b"`, Subtitle: `c\d`, Body: "e"})
	want := `display notification "e" with title "a \"b\"" subtitle "c\\d"`
	if got != want {
		t.Fatalf("got %s", got)
	}
}

func TestOsascriptPostAndSetup(t *testing.T) {
	var posted string
	o := &Osascript{start: func(script string) error { posted = script; return nil }}
	if err := o.Post(Notification{Title: "t", Subtitle: "s", Body: "b"}); err != nil || !strings.Contains(posted, `"t"`) {
		t.Fatalf("post: %q %v", posted, err)
	}
	if changes, err := o.Setup(); changes != nil || err != nil || o.Name() != OsascriptName || o.Remove() != nil {
		t.Fatalf("setup: %v %v", changes, err)
	}
}

func TestOsascriptChecks(t *testing.T) {
	o := &Osascript{run: func(ctx context.Context, _ string) error {
		wantDeadline(ctx, t, 2*time.Second)
		return nil
	}}
	if cs := o.Checks(); len(cs) != 1 || !cs[0].OK {
		t.Fatalf("checks: %+v", cs)
	}
	o.run = func(context.Context, string) error { return errors.New("not allowed") }
	if cs := o.Checks(); cs[0].OK || !strings.Contains(cs[0].Fix, "Script Editor") {
		t.Fatalf("failing checks: %+v", cs)
	}
}

func TestOsascriptRunsTheRealProgram(t *testing.T) {
	if err := runOsascript(context.Background(), "return 1"); err != nil {
		t.Fatalf("run: %v", err)
	}
	if err := runOsascript(context.Background(), "this is not applescript"); err == nil {
		t.Fatal("no error for a bad script")
	}
	if err := startOsascript("return 1"); err != nil {
		t.Fatalf("start: %v", err)
	}
}

func TestKindsDarwin(t *testing.T) {
	if strings.Join(Names(), ",") != "app,osascript,none" || Default != AppName {
		t.Fatalf("names %v default %s", Names(), Default)
	}
	n, err := Open(AppName, Options{Home: "/h", Self: "/b/blueslip"})
	if app, ok := n.(*App); err != nil || !ok || app.Path != "/h/Applications/BlueSlip.app" {
		t.Fatalf("open app: %v %v", n, err)
	}
	if n, err := Open(OsascriptName, Options{}); err != nil || n.Name() != OsascriptName {
		t.Fatalf("open osascript: %v %v", n, err)
	}
}
