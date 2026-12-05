//go:build windows

package main

import (
	"os"
	"os/exec"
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
	movedFrom := filepath.Join(root, "Previous location")
	current := filepath.Join(root, "Downloads", stableLauncherName)
	foreign := filepath.Join(root, "Another install", stableLauncherName)
	download := filepath.Join(root, "Downloads", "TryOmarchy (1).exe")
	missing := filepath.Join(root, "Downloads", "missing.exe")
	for _, path := range []string{stable, current, foreign, download} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeMovedPinDisk(t, dir)
	if err := hostMoveStore().save(moveState{Version: 1, Redirects: map[string]string{movedFrom: dir}}); err != nil {
		t.Fatal(err)
	}
	// The Windows test binary includes the same version resource as the launcher.
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	launcher, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{stable, current, download} {
		if err := os.WriteFile(path, launcher, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd, err := exec.LookPath("cmd.exe")
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.ReadFile(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(foreign, exe, 0o600); err != nil {
		t.Fatal(err)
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
		afterUpdate, want                bool
	}{
		{"stable target", stable, "", legacyTaskbarAppID, dir, false, true},
		{"current download with explicit data dir", current, `-dir "` + dir + `" -start`, legacyTaskbarAppID, dir, false, true},
		{"current download with default data dir", current, "", legacyTaskbarAppID, filepath.Join(root, defaultDataDirectoryName), false, true},
		{"current download defaults elsewhere", current, "", legacyTaskbarAppID, dir, false, false},
		{"current download starts another install", current, `-dir "` + filepath.Dir(foreign) + `"`, legacyTaskbarAppID, dir, false, false},
		{"current download has an empty explicit dir", current, `--dir=""`, legacyTaskbarAppID, filepath.Join(root, defaultDataDirectoryName), false, false},
		{"updated stable launcher with download pin", download, `-dir "` + dir + `" -start`, legacyTaskbarAppID, dir, true, true},
		{"updated stable launcher with pre-move download pin", download, `-dir "` + movedFrom + `" -start`, legacyTaskbarAppID, dir, true, true},
		{"updated stable launcher with default download pin", download, "", legacyTaskbarAppID, filepath.Join(root, defaultDataDirectoryName), true, true},
		{"updated stable launcher with other installation pin", download, `-dir "` + filepath.Dir(foreign) + `"`, legacyTaskbarAppID, dir, true, false},
		{"updated stable launcher with foreign pin", foreign, `-dir "` + dir + `"`, legacyTaskbarAppID, dir, true, false},
		{"updated stable launcher with missing pin target", missing, `-dir "` + dir + `"`, legacyTaskbarAppID, dir, true, false},
		{"updated stable launcher with new ID download pin", download, `-dir "` + dir + `"`, taskbarAppID, dir, true, false},
		{"implicit pin", stable, "", "", dir, false, false},
		{"current ID pin", stable, "", taskbarAppID, dir, false, false},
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
			running := current
			if tc.afterUpdate {
				running = stable
			}
			if got := hasLegacyTaskbarPin(folder, entries, tc.installDir, stable, running); got != tc.want {
				t.Fatalf("matching legacy pin = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestPinnedDownloadUsesItsVersionLocationRules(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	store := hostMoveStore()
	alternate := filepath.Join(root, "Remembered install")
	for _, dir := range []string{store.defaultDir, alternate} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := saveDataLocationPointer(store.defaultDir, alternate); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		version, dir string
		want         bool
	}{
		{"v0.0.11-preview", store.defaultDir, true},
		{"v0.0.11-preview", alternate, false},
		{"v0.0.12-preview", alternate, true},
		{"v0.16.0", alternate, true},
	} {
		if got := pinnedDownloadStartsIn("", tc.dir, tc.version); got != tc.want {
			t.Errorf("%s selects %q = %t, want %t", tc.version, tc.dir, got, tc.want)
		}
	}
	writeMovedPinDisk(t, alternate)
	if err := store.save(moveState{Version: 1, Redirects: map[string]string{store.defaultDir: alternate}}); err != nil {
		t.Fatal(err)
	}
	args := `-dir "` + store.defaultDir + `"`
	if pinnedDownloadStartsIn(args, alternate, "v0.0.14-preview") {
		t.Fatal("a launcher from before moves should still select its explicit directory")
	}
	if !pinnedDownloadStartsIn(args, alternate, "v0.0.18-preview") {
		t.Fatal("a launcher with move support should follow its explicit directory redirect")
	}
	volume := moveVolumeLocation{Volume: `\\?\Volume{11111111-2222-3333-4444-555555555555}\`, Relative: "TryOmarchy"}
	if err := store.save(moveState{
		Version: 1, Redirects: map[string]string{store.defaultDir: alternate},
		Locations: map[string]moveVolumeLocation{alternate: volume},
	}); err != nil {
		t.Fatal(err)
	}
	oldLocator := locateMoveVolume
	t.Cleanup(func() { locateMoveVolume = oldLocator })
	locateMoveVolume = func(moveVolumeLocation) (string, error) { return alternate, nil }
	for _, pinArgs := range []string{"", args} {
		if pinnedDownloadStartsIn(pinArgs, alternate, "v0.0.18-preview") {
			t.Fatalf("a launcher without volume identity support claimed the move for %q", pinArgs)
		}
		if !pinnedDownloadStartsIn(pinArgs, alternate, "v0.10.0") {
			t.Fatalf("a launcher with volume identity support missed the move for %q", pinArgs)
		}
	}
}

func writeMovedPinDisk(t *testing.T, dir string) {
	t.Helper()
	vm := filepath.Join(dir, "vm")
	if err := os.MkdirAll(vm, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vm, "disk.raw"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}
