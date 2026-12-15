package appbundle

import (
	"errors"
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

// testBundle writes a bundle for version 0.5.0 in a temp folder.
func testBundle(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "blueslip-notify")
	mustWrite(t, bin, "binary", 0o755)
	app := filepath.Join(dir, "BlueSlip.app")
	if err := writeBundle(app, bin, "0.5.0"); err != nil {
		t.Fatal(err)
	}
	return app
}

func TestVersionAndIsOurs(t *testing.T) {
	app := testBundle(t)
	if v, err := Version(app); err != nil || v != "0.5.0" {
		t.Fatalf("version %q, %v", v, err)
	}
	if !IsOurs(app) {
		t.Error("our bundle isn't ours")
	}
	if _, err := Version(filepath.Join(t.TempDir(), "Missing.app")); err == nil {
		t.Error("no error for a missing bundle")
	}
}

func TestVersionOfOtherPlists(t *testing.T) {
	app := testBundle(t)
	plist := filepath.Join(app, "Contents", "Info.plist")
	for body, want := range map[string]string{
		"<dict></dict>": "has no",
		"<key>CFBundleShortVersionString</key><true/>":                    "isn't a string",
		"<key>CFBundleShortVersionString</key><string>0.5.0":              "isn't a string",
		"<key>CFBundleIdentifier</key><string>com.example.other</string>": "has no",
	} {
		mustWrite(t, plist, body, 0o600)
		if _, err := Version(app); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", body, err)
		}
		if IsOurs(app) {
			t.Errorf("%s: someone else's bundle is ours", body)
		}
	}
}

func TestIsTemp(t *testing.T) {
	if isTemp("/Users/me/Applications/BlueSlip.app") || !isTemp("/var/folders/x/BlueSlip.app") {
		t.Fatal("wrong answer")
	}
}

func TestBuildFailures(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "blueslip-notify")
	mustWrite(t, bin, "binary", 0o755)
	app := filepath.Join(dir, "BlueSlip.app")
	for failing, want := range map[string]string{"codesign": "codesign: ", lsregister: "lsregister: "} {
		b := Builder{AllowTemp: true, Run: func(name string, _ ...string) error {
			if name == failing {
				return errors.New("refused")
			}
			return nil
		}}
		if err := b.Build(app, bin, "1"); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: %v", failing, err)
		}
	}
	b := Builder{AllowTemp: true, Run: func(string, ...string) error { return nil }}
	err := b.Build(app, filepath.Join(dir, "missing"), "1")
	if err == nil || !strings.Contains(err.Error(), "can't open") {
		t.Errorf("missing notifier: %v", err)
	}
}

// readOnly makes dir read-only until the test ends.
func readOnly(t *testing.T, dir string) {
	t.Helper()
	//nolint:gosec // G302: read-only, so nothing in it can be added or removed
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		//nolint:gosec // G302: the test's own folder, made writable again so it can be removed
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Error(err)
		}
	})
}

func TestWriteBundleCantRemoveOldBundle(t *testing.T) {
	app := filepath.Join(t.TempDir(), "BlueSlip.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents"), 0o750); err != nil {
		t.Fatal(err)
	}
	readOnly(t, app)
	if err := writeBundle(app, "/unused", "1"); err == nil || !strings.Contains(err.Error(), "can't remove") {
		t.Fatalf("got %v", err)
	}
}

func TestWriteBundleCantWrite(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "blueslip-notify")
	mustWrite(t, bin, "binary", 0o755)
	apps := filepath.Join(dir, "Applications")
	if err := os.Mkdir(apps, 0o750); err != nil {
		t.Fatal(err)
	}
	readOnly(t, apps)
	if err := writeBundle(filepath.Join(apps, "BlueSlip.app"), bin, "1"); err == nil ||
		!strings.Contains(err.Error(), "can't create") {
		t.Fatalf("got %v", err)
	}
}

func TestBundleFileWriteFailures(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	mustWrite(t, file, "x", 0o600)
	if err := (bundleFile{path: filepath.Join(file, "sub", "f")}).write(); err == nil ||
		!strings.Contains(err.Error(), "can't create") {
		t.Errorf("folder under a file: %v", err)
	}
	if err := (bundleFile{path: dir}).write(); err == nil || !strings.Contains(err.Error(), "can't write") {
		t.Errorf("a folder in the way: %v", err)
	}
}
