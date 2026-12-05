//go:build windows

package main

import (
	"os"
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
	t.Chdir(data)
	launch.dir = "relative installation"
	if got, want := launch.command(target), `"`+target+`" -dir "`+filepath.Join(data, launch.dir)+`"`; got != want {
		t.Fatalf("relative installation relaunch = %q, want %q", got, want)
	}
	launch.portable = true
	launch.dir = dir
	if got, want := launch.command(target), `"`+target+`" -portable`; got != want {
		t.Fatalf("portable installation relaunch = %q, want %q", got, want)
	}
}

func TestTaskbarIdentityMatchesLegacyPinTargets(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	dir := filepath.Join(root, "Custom install")
	stable := filepath.Join(dir, stableLauncherName)
	current := filepath.Join(root, "Downloads", stableLauncherName)
	foreign := filepath.Join(root, "Another install", stableLauncherName)
	for _, path := range []string{stable, current, foreign} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("launcher"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := procCoInitializeEx.Call(0, 2)
	if int32(hr) >= 0 {
		defer procCoUninitialize.Call()
	} else if uint32(hr) != 0x80010106 {
		t.Fatalf("initializing COM: HRESULT %#x", uint32(hr))
	}
	for _, tc := range []struct {
		name, link, args, id, installDir string
		want                             bool
	}{
		{"stable target", stable, "", legacyTaskbarAppID, dir, true},
		{"current download with explicit data dir", current, `-dir "` + dir + `" -start`, legacyTaskbarAppID, dir, true},
		{"current download with default data dir", current, "", legacyTaskbarAppID, filepath.Join(root, defaultDataDirectoryName), true},
		{"current download defaults elsewhere", current, "", legacyTaskbarAppID, dir, false},
		{"current download starts another install", current, `-dir "` + filepath.Dir(foreign) + `"`, legacyTaskbarAppID, dir, false},
		{"current download has an empty explicit dir", current, `--dir=""`, legacyTaskbarAppID, filepath.Join(root, defaultDataDirectoryName), false},
		{"other executable", foreign, "", legacyTaskbarAppID, dir, false},
		{"implicit pin", stable, "", "", dir, false},
		{"current ID pin", stable, "", taskbarAppID, dir, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			folder := t.TempDir()
			if err := writeShellLinkWithAppID(filepath.Join(folder, "pin.lnk"), tc.link, tc.args, root, tc.id); err != nil {
				t.Fatal(err)
			}
			entries, err := os.ReadDir(folder)
			if err != nil {
				t.Fatal(err)
			}
			if got := hasLegacyTaskbarPin(folder, entries, tc.installDir, stable, current); got != tc.want {
				t.Fatalf("matching legacy pin = %t, want %t", got, tc.want)
			}
		})
	}
}
