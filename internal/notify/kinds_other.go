//go:build !darwin

package notify

// Default is the notifier used when the config names none. No notifier is
// written for this platform yet, so it's "none".
const Default = NoneName

// Kinds lists the notifiers this platform offers.
func Kinds() []Kind { return []Kind{noneKind()} }
