//go:build darwin

package notify

// Default is the notifier used when the config names none: BlueSlip.app.
const Default = AppName

// Kinds lists the notifiers macOS offers.
func Kinds() []Kind { return []Kind{appKind(), osascriptKind(), noneKind()} }
