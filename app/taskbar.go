//go:build windows

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

// The launcher and QEMU window share a taskbar identity. The window property
// store tells Explorer to use the launcher icon and launch command for QEMU.

var (
	ole32                           = syscall.NewLazyDLL("ole32.dll")
	procSHGetPropertyStoreForWindow = shell32.NewProc("SHGetPropertyStoreForWindow") // shell32: setup.go
	procCoInitializeEx              = ole32.NewProc("CoInitializeEx")
	procSetProcessAppID             = shell32.NewProc("SetCurrentProcessExplicitAppUserModelID")
)

type comGUID struct {
	d1 uint32
	d2 uint16
	d3 uint16
	d4 [8]byte
}

type propertyKey struct {
	fmtid comGUID
	pid   uint32
}

type propVariant struct {
	vt         uint16
	r1, r2, r3 uint16
	val        [16]byte
}

var iidIPropertyStore = comGUID{0x886d8eeb, 0x8cf2, 0x4446, [8]byte{0x8d, 0x02, 0xcd, 0xba, 0x1d, 0xbd, 0xcf, 0x99}}

// PKEY_AppUserModel_* share one fmtid; the pid selects the property.
var appUserModelFmtid = comGUID{0x9F4C2855, 0x9F79, 0x4B39, [8]byte{0xA8, 0xD0, 0xE1, 0xD4, 0x2D, 0xE1, 0xD5, 0xF3}}

const (
	pidRelaunchCommand     = 2
	pidRelaunchIcon        = 3
	pidRelaunchDisplayName = 4
	pidAppUserModelID      = 5
	vtLpwstr               = 31
)

//go:uintptrescapes
func comCall(obj uintptr, method int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(method)*unsafe.Sizeof(uintptr(0))))
	all := append([]uintptr{obj}, args...)
	r, _, _ := syscall.SyscallN(fn, all...)
	return r
}

const taskbarAppID = "Omacom.TryOmarchy"

func setProcessTaskbarIdentity(appID string) {
	id, _ := syscall.UTF16PtrFromString(appID)
	if hr, _, _ := procSetProcessAppID.Call(uintptr(unsafe.Pointer(id))); int32(hr) < 0 {
		logf("taskbar process identity: HRESULT %#x", uint32(hr))
	}
}

type taskbarLaunch struct {
	target   string
	dir      string
	appID    string
	portable bool
}

func (launch taskbarLaunch) command(target string) string {
	command := `"` + target + `"`
	if launch.portable {
		return command + " -portable"
	}
	dir := launch.dir
	if absolute, err := filepath.Abs(dir); err == nil {
		dir = absolute
	}
	if args := shortcutArguments(dir); args != "" {
		return command + " " + args
	}
	return command
}

// setTaskbarIdentity brands a QEMU window's taskbar presence as Try Omarchy.
func setTaskbarIdentity(hwnd uintptr, launch taskbarLaunch) {
	target := launch.target
	if target == "" {
		// Portable installs and failed stable copies can still relaunch the
		// executable running this session.
		var err error
		target, err = os.Executable()
		if err != nil {
			return
		}
	}
	// COM apartments belong to OS threads. Do not leave an STA on a pooled
	// Go thread, where it can later prevent camera MTA initialization.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := procCoInitializeEx.Call(0, 2)
	if int32(hr) >= 0 {
		defer procCoUninitialize.Call()
	} else if uint32(hr) != 0x80010106 { // An existing MTA is also usable.
		logf("taskbar identity: COM initialization hr=%#x", hr)
		return
	}
	var ps uintptr
	if hr, _, _ := procSHGetPropertyStoreForWindow.Call(hwnd,
		uintptr(unsafe.Pointer(&iidIPropertyStore)), uintptr(unsafe.Pointer(&ps))); hr != 0 || ps == 0 {
		logf("taskbar identity: SHGetPropertyStoreForWindow hr=%#x", hr)
		return
	}
	defer comCall(ps, 2) // Release
	set := func(pid uint32, text string) {
		if hr := setAppModelString(ps, pid, text); int32(hr) < 0 {
			logf("taskbar identity: property %d HRESULT %#x", pid, uint32(hr))
		}
	}
	set(pidRelaunchCommand, launch.command(target))
	set(pidRelaunchDisplayName, appTitle)
	// An executable icon uses its negative resource ID. versioninfo.rc
	// defines the launcher icon as resource 1.
	set(pidRelaunchIcon, target+",-1")
	// Setting the ID triggers a taskbar refresh, so set it after the relaunch
	// properties so Explorer can resolve the icon before displaying the group.
	set(pidAppUserModelID, launch.appID)

	logf("taskbar identity %s set on window %#x", launch.appID, hwnd)
}

func setAppModelString(ps uintptr, pid uint32, text string) uintptr {
	u, _ := syscall.UTF16PtrFromString(text)
	var value propVariant
	value.vt = vtLpwstr
	*(*uintptr)(unsafe.Pointer(&value.val[0])) = uintptr(unsafe.Pointer(u))
	key := propertyKey{appUserModelFmtid, pid}
	hr := comCall(ps, 6, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&value))) // SetValue
	runtime.KeepAlive(u)
	return hr
}
