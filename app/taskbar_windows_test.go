//go:build windows

package main

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestTaskbarIdentityDoesNotLeakCOMApartment(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// Confirm this thread starts without an apartment, then exercise the
	// taskbar error path. A leaked STA would prevent later camera MTA setup.
	hr := procCall(procCoInitializeEx, 0, coInitMultithreaded)
	if hr < 0 {
		t.Skipf("test thread already has a different apartment: %#x", uint32(hr))
	}
	procCoUninitialize.Call()
	if hr != sOK {
		t.Skip("test thread already has a COM apartment")
	}
	setTaskbarIdentity(0, taskbarLaunch{})
	hr = procCall(procCoInitializeEx, 0, coInitMultithreaded)
	if hr < 0 {
		t.Fatalf("taskbar setup leaked an incompatible COM apartment: %#x", uint32(hr))
	}
	procCoUninitialize.Call()
}

func TestTaskbarRelaunchUsesInstallation(t *testing.T) {
	data := t.TempDir()
	t.Setenv("LOCALAPPDATA", data)
	dir := filepath.Join(data, "Custom installation")
	target := filepath.Join(dir, stableLauncherName)
	launch := taskbarLaunch{target: target, dir: dir}
	if got, want := launch.command(target), `"`+target+`" -dir "`+dir+`"`; got != want {
		t.Fatalf("custom installation relaunch = %q, want %q", got, want)
	}
	launch.dir = filepath.Join(data, defaultDataDirectoryName)
	if got, want := launch.command(target), `"`+target+`"`; got != want {
		t.Fatalf("default installation relaunch = %q, want %q", got, want)
	}
	launch.portable = true
	launch.dir = dir
	if got, want := launch.command(target), `"`+target+`" -portable`; got != want {
		t.Fatalf("portable installation relaunch = %q, want %q", got, want)
	}
}
