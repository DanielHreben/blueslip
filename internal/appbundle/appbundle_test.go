package appbundle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildLaysOutTheBundle(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "blueslip-notify")
	mustWrite(t, bin, "binary", 0o755)
	var ran []string
	b := Builder{AllowTemp: true, Run: func(name string, args ...string) error {
		ran = append(ran, name+" "+strings.Join(args, " "))
		return nil
	}}
	app := filepath.Join(dir, "Applications", "BlueSlip.app")
	if err := b.Build(app, bin, "0.2.0"); err != nil {
		t.Fatal(err)
	}
	got := mustRead(t, filepath.Join(app, "Contents", "MacOS", "blueslip-notify"))
	if string(got) != "binary" {
		t.Fatalf("binary: %q", got)
	}
	plist := mustRead(t, filepath.Join(app, "Contents", "Info.plist"))
	for _, want := range []string{
		"<key>CFBundleIdentifier</key><string>com.danielhreben.blueslip</string>",
		"<key>CFBundleExecutable</key><string>blueslip-notify</string>",
		"<key>CFBundleShortVersionString</key><string>0.2.0</string>",
		"<key>LSUIElement</key><true/>",
		"<key>NSUserNotificationAlertStyle</key><string>alert</string>",
	} {
		if !strings.Contains(string(plist), want) {
			t.Errorf("Info.plist lacks %s", want)
		}
	}
	if len(ran) != 2 || !strings.HasPrefix(ran[0], "codesign --force --sign - ") ||
		!strings.Contains(ran[1], "lsregister -f "+app) {
		t.Fatalf("commands %q", ran)
	}
}

func TestBuildRefusesTempFolders(t *testing.T) {
	// macOS refuses notification permission to apps in temporary folders
	b := Builder{Run: func(string, ...string) error { return nil }}
	err := b.Build("/private/tmp/x/BlueSlip.app", "/bin/true", "0")
	if err == nil || !strings.Contains(err.Error(), "temporary") {
		t.Fatalf("err %v", err)
	}
}

func TestBuildReplacesOldBundle(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "n")
	mustWrite(t, bin, "new", 0o755)
	app := filepath.Join(dir, "A", "BlueSlip.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o750); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(app, "Contents", "stale"), "x", 0o600)
	b := Builder{AllowTemp: true, Run: func(string, ...string) error { return nil }}
	if err := b.Build(app, bin, "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(app, "Contents", "stale")); !os.IsNotExist(err) {
		t.Error("stale file kept")
	}
}

// Notifications show the app's icon; without one macOS shows a blank one.
func TestBuildAddsTheIcon(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "blueslip-notify")
	mustWrite(t, bin, "binary", 0o755)
	b := Builder{AllowTemp: true, Run: func(string, ...string) error { return nil }}
	app := filepath.Join(dir, "BlueSlip.app")
	if err := b.Build(app, bin, "0.3.0"); err != nil {
		t.Fatal(err)
	}
	icon := mustRead(t, filepath.Join(app, "Contents", "Resources", "blueslip.icns"))
	if len(icon) < 1000 || string(icon[:4]) != "icns" {
		t.Fatalf("icon: %d bytes", len(icon))
	}
	plist := mustRead(t, filepath.Join(app, "Contents", "Info.plist"))
	if !strings.Contains(string(plist), "<key>CFBundleIconFile</key><string>blueslip</string>") {
		t.Error("Info.plist names no icon")
	}
}

func mustWrite(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: a path inside the test's own temp folder
	if err != nil {
		t.Fatal(err)
	}
	return b
}
