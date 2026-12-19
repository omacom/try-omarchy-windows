//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestLauncherMenuGuard(t *testing.T) {
	name := fmt.Sprintf("TryOmarchy-Test-%d", os.Getpid())
	first, err := acquireLauncherMenu(name)
	if err != nil || first == 0 {
		t.Fatalf("first lock: %d, %v", first, err)
	}
	defer procCloseHandle.Call(first)
	second, err := acquireLauncherMenu(name)
	if second != 0 {
		procCloseHandle.Call(second)
	}
	if err != nil || second != 0 {
		t.Fatalf("duplicate lock: %d, %v", second, err)
	}
	// A distinct test installation can still open a launcher independently.
	other, err := acquireLauncherMenu(name + "-other")
	if err != nil || other == 0 {
		t.Fatalf("independent lock: %d, %v", other, err)
	}
	procCloseHandle.Call(other)
}

// Exercise the actual executable in an isolated directory. Neither case boots
// a guest: Close must exit, and Settings must save without launching.
func TestLauncherWindowKeyboard(t *testing.T) {
	launcher := os.Getenv("TRYOMARCHY_LAUNCHER_TEST_EXE")
	if os.Getenv("TRYOMARCHY_UI_TEST") != "1" || launcher == "" {
		t.Skip("requires interactive Windows and TRYOMARCHY_LAUNCHER_TEST_EXE")
	}
	for _, settingsOnly := range []bool{false, true} {
		name := "launcher Enter on Close"
		if settingsOnly {
			name = "settings Enter saves without boot"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if settingsOnly {
				// The memory field only feeds settings in the Manual profile;
				// presets size the guest at launch instead.
				if err := saveResourcePreferences(dir, resourceManual); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"-dir", dir}
			titleText := appTitle
			if settingsOnly {
				args = append(args, "-settings")
				titleText += " settings"
			}
			cmd := exec.Command(launcher, args...)
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			defer func() { _ = cmd.Process.Kill() }()
			class, _ := syscall.UTF16PtrFromString("TryOmarchySettings")
			title, _ := syscall.UTF16PtrFromString(titleText)
			var window, target uintptr
			for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
				window, _, _ = user32.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)))
				if window != 0 {
					var owner uint32
					procGetWindowThreadProcessId.Call(window, uintptr(unsafe.Pointer(&owner)))
					if owner == uint32(cmd.Process.Pid) {
						id := uintptr(settingsCancelID)
						if settingsOnly {
							id = settingsMemID
						}
						target = findSettingsControl(window, id)
						if target != 0 {
							break
						}
					}
				}
				time.Sleep(25 * time.Millisecond)
			}
			if target == 0 {
				t.Fatal("launcher controls did not appear")
			}
			if settingsOnly {
				value, _ := syscall.UTF16PtrFromString("1")
				procSendMessageW.Call(target, wmSettext, 0, uintptr(unsafe.Pointer(value)))
			}
			procPostMessageW.Call(target, wmKeydown, 13, 0)
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(10 * time.Second):
				procPostMessageW.Call(window, wmClose, 0, 0)
				t.Fatal("Enter did not finish the window")
			}
			if settingsOnly {
				settings, err := loadSettings(settingsPath(dir))
				if err != nil || settings.MemoryMiB != 1024 {
					t.Fatalf("saved memory: %d, error: %v", settings.MemoryMiB, err)
				}
			} else if _, err := os.Stat(settingsPath(dir)); !os.IsNotExist(err) {
				t.Fatalf("Close unexpectedly wrote settings: %v", err)
			}
		})
	}
}

func TestAutomaticStartSettingNative(t *testing.T) {
	launcher := os.Getenv("TRYOMARCHY_LAUNCHER_TEST_EXE")
	if os.Getenv("TRYOMARCHY_UI_TEST") != "1" || launcher == "" {
		t.Skip("requires interactive Windows and TRYOMARCHY_LAUNCHER_TEST_EXE")
	}
	dir := t.TempDir()
	cmd := exec.Command(launcher, "-dir", dir, "-settings")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() { _ = cmd.Process.Kill() }()
	class, _ := syscall.UTF16PtrFromString("TryOmarchySettings")
	title, _ := syscall.UTF16PtrFromString(appTitle + " settings")
	var window, checkbox uintptr
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
		window, _, _ = user32.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)))
		if window != 0 {
			var owner uint32
			procGetWindowThreadProcessId.Call(window, uintptr(unsafe.Pointer(&owner)))
			if owner == uint32(cmd.Process.Pid) {
				checkbox = findSettingsControl(window, settingsStartAutomaticallyID)
				if checkbox != 0 {
					break
				}
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if checkbox == 0 {
		t.Fatal("automatic startup control did not appear")
	}
	procSendMessageW.Call(checkbox, 0x00f5, 0, 0) // BM_CLICK
	procSendMessageW.Call(window, wmCommand, settingsSaveID, 0)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		procPostMessageW.Call(window, wmClose, 0, 0)
		t.Fatal("saving automatic startup did not close Settings")
	}
	prefs, err := loadLaunchPreferences(dir)
	if err != nil || !prefs.StartAutomatically {
		t.Fatalf("automatic startup preference = %#v, error: %v", prefs, err)
	}
}

func TestSignInFullscreenSettingsNative(t *testing.T) {
	launcher := os.Getenv("TRYOMARCHY_LAUNCHER_TEST_EXE")
	if os.Getenv("TRYOMARCHY_UI_TEST") != "1" || launcher == "" {
		t.Skip("requires interactive Windows and TRYOMARCHY_LAUNCHER_TEST_EXE")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, stableLauncherName)
	if err := copyLauncher(launcher, target, os.Rename); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syncSignInShortcut(target, dir, false) })
	monitors := hostMonitors()
	if len(monitors) == 0 || monitors[0].Name == "" {
		t.Fatal("no named Windows display")
	}
	for _, enable := range []bool{true, false} {
		cmd := exec.Command(launcher, "-dir", dir, "-settings")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		class, _ := syscall.UTF16PtrFromString("TryOmarchySettings")
		title, _ := syscall.UTF16PtrFromString(appTitle + " settings")
		var window, signIn, full, display uintptr
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
			window, _, _ = user32.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)))
			if window != 0 {
				var owner uint32
				procGetWindowThreadProcessId.Call(window, uintptr(unsafe.Pointer(&owner)))
				if owner == uint32(cmd.Process.Pid) {
					signIn = findSettingsControl(window, settingsLaunchAtSignInID)
					full = findSettingsControl(window, settingsFullID)
					display = findSettingsControl(window, settingsFullscreenDisplayID)
					if signIn != 0 && full != 0 && display != 0 {
						break
					}
				}
			}
			time.Sleep(25 * time.Millisecond)
		}
		if signIn == 0 || full == 0 || display == 0 {
			_ = cmd.Process.Kill()
			t.Fatal("sign-in or fullscreen control did not appear")
		}
		procSendMessageW.Call(signIn, 0x00f5, 0, 0) // BM_CLICK
		if enable {
			procSendMessageW.Call(full, 0x00f5, 0, 0)
		}
		procSendMessageW.Call(display, 0x14e, 2, 0) // first named display (after automatic and all displays)
		procSendMessageW.Call(window, wmCommand, settingsSaveID, 0)
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			procPostMessageW.Call(window, wmClose, 0, 0)
			_ = cmd.Process.Kill()
			t.Fatal("saving sign-in startup did not close Settings")
		}
		prefs, err := loadLaunchPreferences(dir)
		if err != nil || prefs.LaunchAtSignIn != enable {
			t.Fatalf("sign-in preference = %#v, error %v", prefs, err)
		}
		settings, err := loadSettings(settingsPath(dir))
		if err != nil || !settings.Fullscreen || settings.FullscreenDisplay != monitors[0].Name {
			t.Fatalf("fullscreen preference = %#v, error %v", settings, err)
		}
		path, err := signInShortcutPath(dir)
		if err != nil {
			t.Fatal(err)
		}
		if enable {
			linkTarget, args, err := readShellLink(path)
			if err != nil || !sameShortcutTarget(linkTarget, target) || !strings.Contains(args, "-start") {
				t.Fatalf("sign-in shortcut = %q %q, error %v", linkTarget, args, err)
			}
		} else if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("sign-in shortcut remains after disabling: %v", err)
		}
	}
}

func TestSnapshotsWindowHiddenStartup(t *testing.T) {
	launcher := os.Getenv("TRYOMARCHY_LAUNCHER_TEST_EXE")
	if os.Getenv("TRYOMARCHY_UI_TEST") != "1" || launcher == "" {
		t.Skip("requires interactive Windows and TRYOMARCHY_LAUNCHER_TEST_EXE")
	}
	cmd := exec.Command(launcher, "-dir", t.TempDir(), "-recovery", "snapshots")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() { _ = cmd.Process.Kill() }()
	class, _ := syscall.UTF16PtrFromString("TryOmarchySnapshots")
	var window uintptr
	visible := false
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		window, _, _ = user32.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(class)), 0)
		if window != 0 {
			var owner uint32
			procGetWindowThreadProcessId.Call(window, uintptr(unsafe.Pointer(&owner)))
			shown, _, _ := user32.NewProc("IsWindowVisible").Call(window)
			if owner == uint32(cmd.Process.Pid) && shown != 0 {
				visible = true
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !visible {
		t.Fatal("Snapshots did not show its native window")
	}
	procPostMessageW.Call(window, wmClose, 0, 0)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Snapshots did not exit after closing")
	}
}

func findSettingsControl(window, id uintptr) uintptr {
	control, _, _ := user32.NewProc("GetDlgItem").Call(window, id)
	if control == 0 {
		viewport, _, _ := user32.NewProc("GetDlgItem").Call(window, settingsViewportID)
		control, _, _ = user32.NewProc("GetDlgItem").Call(viewport, id)
	}
	return control
}
