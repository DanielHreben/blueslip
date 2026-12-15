// Package appbundle assembles BlueSlip.app, the small macOS app that posts
// Blue Slip's notifications. macOS shows notifications only for an app (an
// osascript notice belongs to Script Editor, which opens when clicked).
package appbundle

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// BundleID is the app's identity; macOS keeps the notification permission by it.
const BundleID = "com.danielhreben.blueslip"

// Executable is the binary's name inside the bundle.
const Executable = "blueslip-notify"

// icon is the app's icon, shown on its notifications (tools/icon/make.sh).
//
//go:embed blueslip.icns
var icon []byte

const lsregister = "/System/Library/Frameworks/CoreServices.framework/Frameworks/" +
	"LaunchServices.framework/Support/lsregister"

const (
	dirMode    = 0o750 // the app is the owner's own, in ~/Applications
	dataMode   = 0o600
	binaryMode = 0o755
)

// Builder builds the bundle. Run runs an external command (codesign,
// lsregister); tests replace it.
type Builder struct {
	Run       func(name string, args ...string) error
	AllowTemp bool // tests only: macOS refuses notifications to apps in temporary folders
}

func isTemp(p string) bool {
	for _, t := range []string{"/tmp/", "/private/tmp/", "/var/folders/", "/private/var/folders/"} {
		if strings.HasPrefix(p, t) {
			return true
		}
	}
	return false
}

// Build writes app (…/BlueSlip.app) from the notifier binary, replacing any
// old bundle, signs it locally (ad hoc) and registers it with macOS.
func (b Builder) Build(app, notifier, version string) error {
	if !b.AllowTemp && isTemp(app) {
		return fmt.Errorf("%s is in a temporary folder: macOS won't allow its notifications; use ~/Applications", app)
	}
	if err := writeBundle(app, notifier, version); err != nil {
		return err
	}
	if err := b.Run("codesign", "--force", "--sign", "-", app); err != nil {
		return fmt.Errorf("codesign: %w", err)
	}
	if err := b.Run(lsregister, "-f", app); err != nil {
		return fmt.Errorf("lsregister: %w", err)
	}
	return nil
}

// writeBundle lays out the files of the bundle, replacing any old one.
func writeBundle(app, notifier, version string) error {
	if err := os.RemoveAll(app); err != nil {
		return fmt.Errorf("can't remove the old %s: %w", app, err)
	}
	macos := filepath.Join(app, "Contents", "MacOS")
	if err := os.MkdirAll(macos, dirMode); err != nil {
		return fmt.Errorf("can't create %s: %w", macos, err)
	}
	if err := copyFile(notifier, filepath.Join(macos, Executable)); err != nil {
		return err
	}
	res := filepath.Join(app, "Contents", "Resources")
	if err := os.MkdirAll(res, dirMode); err != nil {
		return fmt.Errorf("can't create %s: %w", res, err)
	}
	iconPath := filepath.Join(res, "blueslip.icns")
	if err := os.WriteFile(iconPath, icon, dataMode); err != nil {
		return fmt.Errorf("can't write %s: %w", iconPath, err)
	}
	plistPath := filepath.Join(app, "Contents", "Info.plist")
	if err := os.WriteFile(plistPath, []byte(infoPlist(version)), dataMode); err != nil {
		return fmt.Errorf("can't write %s: %w", plistPath, err)
	}
	return nil
}

// discard drops the error of a best-effort step.
func discard(error) {}

func copyFile(from, to string) error {
	in, err := os.Open(from) //nolint:gosec // G304: copying the notifier binary the caller names is the point
	if err != nil {
		return fmt.Errorf("can't open %s: %w", from, err)
	}
	defer func() { discard(in.Close()) }() // read-only: a failed close loses nothing
	const flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	out, err := os.OpenFile(to, flags, binaryMode) //nolint:gosec // G304: a path inside the bundle being built
	if err != nil {
		return fmt.Errorf("can't create %s: %w", to, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		return fmt.Errorf("can't copy %s to %s: %w", from, to, errors.Join(err, out.Close()))
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("can't write %s: %w", to, err)
	}
	return nil
}

func infoPlist(version string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>` + BundleID + `</string>
<key>CFBundleName</key><string>Blue Slip</string>
<key>CFBundleDisplayName</key><string>Blue Slip</string>
<key>CFBundleIconFile</key><string>blueslip</string>
<key>CFBundleExecutable</key><string>` + Executable + `</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>` + version + `</string>
<key>CFBundleVersion</key><string>` + version + `</string>
<key>LSUIElement</key><true/>
<key>NSUserNotificationAlertStyle</key><string>alert</string>
</dict></plist>
`
}

// Version is the release the bundle at app was built for, from its Info.plist.
func Version(app string) (string, error) {
	return plistString(app, "CFBundleShortVersionString")
}

// IsOurs reports whether app is a bundle this package built: its Info.plist
// carries Blue Slip's bundle ID.
func IsOurs(app string) bool {
	id, err := plistString(app, "CFBundleIdentifier")
	return err == nil && id == BundleID
}

// plistString reads one string value from the bundle's Info.plist, as
// infoPlist writes it: <key>name</key><string>value</string>.
func plistString(app, key string) (string, error) {
	p := filepath.Join(app, "Contents", "Info.plist")
	b, err := os.ReadFile(p) //nolint:gosec // G304: the bundle's own Info.plist
	if err != nil {
		return "", fmt.Errorf("can't read %s: %w", p, err)
	}
	_, rest, ok := strings.Cut(string(b), "<key>"+key+"</key>")
	if !ok {
		return "", fmt.Errorf("%s has no %s", p, key)
	}
	rest = strings.TrimSpace(rest)
	value, ok := strings.CutPrefix(rest, "<string>")
	if !ok {
		return "", fmt.Errorf("%s: %s isn't a string", p, key)
	}
	value, _, ok = strings.Cut(value, "</string>")
	if !ok {
		return "", fmt.Errorf("%s: %s isn't a string", p, key)
	}
	return value, nil
}
