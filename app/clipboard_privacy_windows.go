//go:build windows

package main

import (
	"runtime"
	"syscall"
	"unsafe"
)

func registeredClipboardFormat(name string) uintptr {
	text, _ := syscall.UTF16PtrFromString(name)
	id, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(text)))
	return id
}

// Registering an existing name returns its id.
var clipboardPrivacyFormatIDs = map[string]uintptr{
	clipboardFormatExcludeMonitors: registeredClipboardFormat(clipboardFormatExcludeMonitors),
	clipboardFormatViewerIgnore:    registeredClipboardFormat(clipboardFormatViewerIgnore),
	clipboardFormatHistory:         registeredClipboardFormat(clipboardFormatHistory),
	clipboardFormatCloud:           registeredClipboardFormat(clipboardFormatCloud),
}

type windowsClipboardPrivacy struct{}

func (windowsClipboardPrivacy) available(name string) bool {
	id := clipboardPrivacyFormatIDs[name]
	if id == 0 {
		return false
	}
	offered, _, _ := procIsClipboardFormatAvail.Call(id)
	return offered != 0
}

func (windowsClipboardPrivacy) flag(name string) (uint32, bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !openClipboard() {
		return 0, false
	}
	defer procCloseClipboard.Call()
	data, status := clipboardGlobalBytesStatus(clipboardPrivacyFormatIDs[name], 64)
	if status == clipboardRetry {
		return 0, false
	}
	// A flag that is present but empty, oversized or too short to hold a
	// DWORD does not say "allowed". Treat it as the owner asking for privacy.
	if status != clipboardReady || len(data) < 4 {
		return 0, true
	}
	return uint32(data[0]) | uint32(data[1])<<8 | uint32(data[2])<<16 | uint32(data[3])<<24, true
}

// clipboardHostShareable is the clipboard bridge's check before it reads the
// Windows clipboard for the guest.
func clipboardHostShareable() clipboardReadStatus {
	return clipboardHostPrivacy(windowsClipboardPrivacy{})
}
