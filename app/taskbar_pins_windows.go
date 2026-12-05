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
	versionDLL              = syscall.NewLazyDLL("api-ms-win-core-version-l1-1-0.dll")
	procFileVersionInfoSize = versionDLL.NewProc("GetFileVersionInfoSizeW")
	procFileVersionInfo     = versionDLL.NewProc("GetFileVersionInfoW")
	procVerQueryValue       = versionDLL.NewProc("VerQueryValueW")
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
	runningStable := stable != "" && current != "" && sameShortcutTarget(current, stable)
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
		// The updater restarts the stable launcher while the pin can still
		// point to the old download. In either case the shortcut must select
		// this installation before its download can choose the group.
		runningTarget := current != "" && sameShortcutTarget(target, current)
		if !runningTarget && !runningStable {
			continue
		}
		if pinnedDownloadStartsIn(arguments, dir) && (runningTarget || isTryOmarchyLauncher(target)) {
			return true
		}
	}
	return false
}

func isTryOmarchyLauncher(path string) bool {
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".exe") {
		return false
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return false
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	var ignored uint32
	size, _, _ := procFileVersionInfoSize.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&ignored)))
	if size == 0 || size > 64<<10 {
		return false
	}
	data := make([]byte, size)
	ok, _, _ := procFileVersionInfo.Call(uintptr(unsafe.Pointer(name)), 0, size, uintptr(unsafe.Pointer(&data[0])))
	if ok == 0 {
		return false
	}
	// Shipped launchers use this string table in versioninfo.rc. These
	// strings also identify a download that was renamed after saving it.
	for _, field := range [...]struct{ key, value string }{
		{"OriginalFilename", stableLauncherName},
		{"InternalName", "TryOmarchy"},
		{"ProductName", "Try Omarchy"},
	} {
		query, _ := syscall.UTF16PtrFromString(`\StringFileInfo\040904b0\` + field.key)
		var value *uint16
		var length uint32
		ok, _, _ := procVerQueryValue.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(query)),
			uintptr(unsafe.Pointer(&value)), uintptr(unsafe.Pointer(&length)))
		if ok == 0 || value == nil || length != uint32(len(field.value)+1) ||
			syscall.UTF16ToString(unsafe.Slice(value, length)) != field.value {
			return false
		}
	}
	return true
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
