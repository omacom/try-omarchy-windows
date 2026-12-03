package main

// Password managers and other apps mark what they copy so that clipboard
// tools leave it alone. Windows' own clipboard history and cloud sync honor
// these registered formats; sharing the clipboard with the guest is the same
// kind of copy to another place, so it honors them too.
const (
	// Present with any value: keep this copy out of every clipboard tool.
	clipboardFormatExcludeMonitors = "ExcludeClipboardContentFromMonitorProcessing"
	// The older convention used by KeePass and others, also by presence.
	clipboardFormatViewerIgnore = "Clipboard Viewer Ignore"
	// DWORD values: 0 keeps the copy out of history, or off other devices.
	clipboardFormatHistory = "CanIncludeInClipboardHistory"
	clipboardFormatCloud   = "CanUploadToCloudClipboard"
)

// clipboardPrivacyFormats is the clipboard as the privacy check sees it.
type clipboardPrivacyFormats interface {
	// available reports whether the clipboard offers the named format.
	available(name string) bool
	// flag reads a DWORD format. ok is false when it could not be read just
	// now, for example because another program holds the clipboard.
	flag(name string) (value uint32, ok bool)
}

// clipboardHostPrivacy decides whether the current Windows clipboard may go
// to the guest: clipboardReady when it may, clipboardRejected when its owner
// asked for it to stay put, and clipboardRetry when that could not be read
// yet. A copy is never shared on a guess.
func clipboardHostPrivacy(formats clipboardPrivacyFormats) clipboardReadStatus {
	if formats.available(clipboardFormatExcludeMonitors) || formats.available(clipboardFormatViewerIgnore) {
		return clipboardRejected
	}
	for _, name := range []string{clipboardFormatHistory, clipboardFormatCloud} {
		if !formats.available(name) {
			continue
		}
		value, ok := formats.flag(name)
		if !ok {
			return clipboardRetry
		}
		if value == 0 {
			return clipboardRejected
		}
	}
	return clipboardReady
}
