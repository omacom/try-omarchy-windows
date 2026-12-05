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
		version := currentVersion
		if !runningTarget {
			version = pinnedLauncherVersion(target)
			if version == "" {
				continue
			}
		}
		if pinnedDownloadStartsIn(arguments, dir, version) {
			return true
		}
	}
	return false
}

func pinnedLauncherVersion(path string) string {
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".exe") {
		return ""
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	var ignored uint32
	size, _, _ := procFileVersionInfoSize.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&ignored)))
	if size == 0 || size > 64<<10 {
		return ""
	}
	data := make([]byte, size)
	ok, _, _ := procFileVersionInfo.Call(uintptr(unsafe.Pointer(name)), 0, size, uintptr(unsafe.Pointer(&data[0])))
	if ok == 0 {
		return ""
	}
	read := func(key string) string {
		query, _ := syscall.UTF16PtrFromString(`\StringFileInfo\040904b0\` + key)
		var value *uint16
		var length uint32
		ok, _, _ := procVerQueryValue.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(query)),
			uintptr(unsafe.Pointer(&value)), uintptr(unsafe.Pointer(&length)))
		if ok == 0 || value == nil || length == 0 || length > 64 {
			return ""
		}
		return syscall.UTF16ToString(unsafe.Slice(value, length))
	}
	// These strings identify the product even when the download was renamed.
	if read("OriginalFilename") != stableLauncherName || read("InternalName") != "TryOmarchy" ||
		read("ProductName") != "Try Omarchy" {
		return ""
	}
	version := read("ProductVersion")
	if _, ok := parseReleaseVersion(version); !ok {
		return ""
	}
	return version
}

func pinnedDownloadStartsIn(arguments, dir, version string) bool {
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
	store := hostMoveStore()
	requested := flags.String("dir", store.defaultDir, "")
	flags.Bool("start", false, "")
	flags.Bool("launcher", false, "")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || !filepath.IsAbs(*requested) {
		return false
	}
	selected := *requested
	explicit := false
	flags.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "dir" })
	// Match the target launcher's startup order. Preview 18 introduced
	// move redirects, and preview 12 introduced remembered locations.
	if !updateIsNewer("v0.0.18-preview", version) {
		state, err := store.load()
		if err != nil {
			return false
		}
		// Older move readers reject the volume identity fields written since v0.10.0.
		if updateIsNewer("v0.10.0", version) &&
			(len(state.Locations) > 0 || state.Pending != nil && state.Pending.Volume != nil ||
				state.Retained != nil && state.Retained.Volume != nil) {
			return false
		}
		resolved, err := resolveMovedDirectory(state, selected)
		if err != nil {
			return false
		}
		explicit = explicit || !pathsEqual(selected, resolved)
		selected = resolved
	}
	if !explicit && !updateIsNewer("v0.0.12-preview", version) {
		var err error
		selected, _, err = resolveStandardDataDirectory(store.defaultDir, selected, false, false, nil)
		if err != nil {
			return false
		}
	}
	return sameShortcutTarget(selected, dir)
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
