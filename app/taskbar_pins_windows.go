//go:build windows

package main

import (
	"flag"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	folderIDUserPinned      = comGUID{0x9e3995ab, 0x1f9c, 0x4f13, [8]byte{0xb8, 0x27, 0x48, 0xb2, 0x4b, 0x6c, 0x71, 0x74}}
	appUserModelIDKey       = propertyKey{appUserModelFmtid, pidAppUserModelID}
	procSHGetKnownFolder    = shell32.NewProc("SHGetKnownFolderPath")
	procSHGetLinkProperties = shell32.NewProc("SHGetPropertyStoreFromParsingName")
	procPropVariantClear    = ole32.NewProc("PropVariantClear")
)

const legacyTaskbarAppID = "SouthForge.TryOmarchy"

// Existing pins with the previous explicit ID keep that group. Windows can
// merge a pin into the new group after a property edit yet fail to relaunch
// it. Leave the link and Explorer's pin state alone.
func installationTaskbarAppID(dir string) string {
	stable := filepath.Join(dir, stableLauncherName)
	if info, err := os.Stat(stable); err != nil || !info.Mode().IsRegular() {
		stable = ""
	}
	current, _ := os.Executable()
	var path *uint16
	hr, _, _ := procSHGetKnownFolder.Call(uintptr(unsafe.Pointer(&folderIDUserPinned)), 0, 0, uintptr(unsafe.Pointer(&path)))
	if int32(hr) < 0 || path == nil {
		return taskbarAppID
	}
	folder := filepath.Join(utf16PtrString(path), "TaskBar")
	procCoTaskMemFree.Call(uintptr(unsafe.Pointer(path)))
	entries, err := os.ReadDir(folder)
	if err != nil {
		return taskbarAppID
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ = procCoInitializeEx.Call(0, 2)
	if int32(hr) >= 0 {
		defer procCoUninitialize.Call()
	} else if uint32(hr) != 0x80010106 { // An existing MTA is also usable.
		return taskbarAppID
	}
	if hasLegacyTaskbarPin(folder, entries, dir, stable, current) {
		return legacyTaskbarAppID
	}
	return taskbarAppID
}

func hasLegacyTaskbarPin(folder string, entries []os.DirEntry, dir, stable, current string) bool {
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.EqualFold(filepath.Ext(entry.Name()), ".lnk") {
			continue
		}
		path := filepath.Join(folder, entry.Name())
		if shortcutAppID(path) != legacyTaskbarAppID {
			continue
		}
		target, arguments, err := readShellLink(path)
		if err != nil {
			continue
		}
		if stable != "" && sameShortcutTarget(target, stable) {
			return true
		}
		// The old release also used the running executable in pin metadata.
		// A download can start several installations, so verify where this
		// shortcut would launch before letting it choose the group.
		if current != "" && sameShortcutTarget(target, current) && pinnedDownloadStartsIn(arguments, dir) {
			return true
		}
	}
	return false
}

func pinnedDownloadStartsIn(arguments, dir string) bool {
	command, err := syscall.UTF16PtrFromString(`"TryOmarchy.exe" ` + arguments)
	if err != nil {
		return false
	}
	var count int32
	argv, err := syscall.CommandLineToArgv(command, &count)
	if err != nil {
		return false
	}
	defer syscall.LocalFree(syscall.Handle(uintptr(unsafe.Pointer(argv))))
	if count < 1 || int(count) > len(argv) {
		return false
	}
	args := make([]string, 0, count-1)
	for _, arg := range argv[1:count] {
		args = append(args, syscall.UTF16ToString(arg[:]))
	}
	flags := flag.NewFlagSet("taskbar shortcut", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	defaultDir := defaultDataDirectory()
	selected, _, _ := resolveStandardDataDirectory(defaultDir, defaultDir, false, false, nil)
	requested := flags.String("dir", selected, "")
	flags.Bool("start", false, "")
	flags.Bool("launcher", false, "")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return false
	}
	return filepath.IsAbs(*requested) && sameShortcutTarget(*requested, dir)
}

func shortcutAppID(path string) string {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	const gpsHandlerPropertiesOnly = 1
	var store uintptr
	hr, _, _ := procSHGetLinkProperties.Call(uintptr(unsafe.Pointer(name)), 0, gpsHandlerPropertiesOnly,
		uintptr(unsafe.Pointer(&iidIPropertyStore)), uintptr(unsafe.Pointer(&store)))
	if int32(hr) < 0 || store == 0 {
		return ""
	}
	defer comCall(store, 2) // Release

	var value propVariant
	hr = comCall(store, 5, uintptr(unsafe.Pointer(&appUserModelIDKey)), uintptr(unsafe.Pointer(&value))) // GetValue
	defer procPropVariantClear.Call(uintptr(unsafe.Pointer(&value)))
	if int32(hr) < 0 || value.vt != vtLpwstr {
		return ""
	}
	return utf16PtrString(*(**uint16)(unsafe.Pointer(&value.val[0])))
}
