// Package appbundle assembles BlueSlip.app, the small macOS app that posts
// Blue Slip's notifications. macOS shows notifications only for an app (an
// osascript notice belongs to Script Editor, which opens when clicked).
package appbundle

import (
	_ "embed"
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

const lsregister = "/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"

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
	if err := os.RemoveAll(app); err != nil {
		return err
	}
	macos := filepath.Join(app, "Contents", "MacOS")
	if err := os.MkdirAll(macos, 0o755); err != nil {
		return err
	}
	if err := copyFile(notifier, filepath.Join(macos, Executable)); err != nil {
		return err
	}
	res := filepath.Join(app, "Contents", "Resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(res, "blueslip.icns"), icon, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(infoPlist(version)), 0o644); err != nil {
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

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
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
