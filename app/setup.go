//go:build windows

package main

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// First-run machine setup: everything bootstrap.ps1 did, done by the app
// itself so tryomarchy.com can honestly say "download one file and open it".
// Two machine-wide pieces are handled here:
//
//   - Windows Hypervisor Platform. Checked unprivileged via WinHvPlatform.dll
//     (WHvGetCapability answers "is the hypervisor running", which is the
//     question - the feature being enabled but unbooted still means WHPX
//     fails). Enabling relaunches this exe elevated (-enable-whp) to run dism,
//     and Windows then needs its one restart.
//   - QEMU. A portable WINQ-EMU tree (the validated GPU stack, same bin/
//     layout as C:\WINQ-EMU) is downloaded from the release into
//     %LOCALAPPDATA%\TryOmarchy\runtime, SHA256-verified like the image.
//     It always wins. A WINQ-EMU tree elsewhere is used only when named
//     with -winq, and stock QEMU from the old bootstrap only when the
//     runtime cannot be set up.

const (
	legacyRuntimeRelease  = "https://github.com/tsouth89/try-omarchy-windows/releases/download/v0.0.6-preview"
	legacyRuntimeManifest = "83f4a9cda6ee621c1e3ed756282aed18ca4dc719524d269ea6bbb76ff102229a"
	legacyRuntimeArchive  = "bc4575388cb81caf2c55960d25484177253fc60a4c4faa58c30e884555d076c8"
)

var (
	winhv                   = syscall.NewLazyDLL("WinHvPlatform.dll")
	procWHvGetCapability    = winhv.NewProc("WHvGetCapability")
	shell32                 = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteExW     = shell32.NewProc("ShellExecuteExW")
	procWaitForSingleObject = kernel32.NewProc("WaitForSingleObject")
	procGetExitCodeProcess  = kernel32.NewProc("GetExitCodeProcess")
	procCloseHandle         = kernel32.NewProc("CloseHandle")
	procGetTickCount64      = kernel32.NewProc("GetTickCount64")
)

const (
	mbIconInfo     = 0x40
	mbIconQuestion = 0x20
	mbYesNo        = 0x04
	mbYesNoCancel  = 0x03
	mbOkCancel     = 0x01
	idOk           = 1
	idCancel       = 2
	idYes          = 6
	idNo           = 7

	seeMaskNoCloseProcess = 0x40
	errorCancelled        = 1223 // user said No to the UAC prompt
	dismRebootRequired    = 3010
	createNoWindow        = 0x08000000
)

func msgBox(text string, flags uintptr) int {
	t, _ := syscall.UTF16PtrFromString(text)
	c, _ := syscall.UTF16PtrFromString(appTitle)
	r, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), flags|mbFront)
	return int(r)
}

// whpPresent reports whether the Windows hypervisor is actually running - the
// exact condition WHPX needs. False on a fresh machine (feature off), after
// enabling but before the reboot, and when virtualization is off in firmware.
func whpPresent() bool {
	if winhv.Load() != nil || procWHvGetCapability.Find() != nil {
		return false
	}
	var present, written uint32
	// capability code 0 = WHvCapabilityCodeHypervisorPresent
	hr, _, _ := procWHvGetCapability.Call(0, uintptr(unsafe.Pointer(&present)), 4, uintptr(unsafe.Pointer(&written)))
	return hr == 0 && present != 0
}

// runDismEnable is the whole life of the elevated instance (-enable-whp):
// enable the feature, hand dism's exit code (0 ok, 3010 reboot needed) back
// to the waiting unelevated parent.
func runDismEnable() int {
	cmd := exec.Command(system32("dism.exe"), "/online", "/enable-feature",
		"/featurename:HypervisorPlatform", "/all", "/norestart", "/quiet")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	err := cmd.Run()
	if err == nil {
		return 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode()
	}
	return 1
}

type shellExecuteInfo struct {
	cbSize         uint32
	fMask          uint32
	hwnd           uintptr
	lpVerb         *uint16
	lpFile         *uint16
	lpParameters   *uint16
	lpDirectory    *uint16
	nShow          int32
	hInstApp       uintptr
	lpIDList       uintptr
	lpClass        *uint16
	hkeyClass      uintptr
	dwHotKey       uint32
	hIconOrMonitor uintptr
	hProcess       uintptr
}

// runElevated relaunches this exe with args through the UAC prompt and waits
// for its exit code. Returns errorCancelled when the user declines the prompt.
func runElevated(args string) (int, error) {
	self, err := os.Executable()
	if err != nil {
		return 0, err
	}
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString(self)
	params, _ := syscall.UTF16PtrFromString(args)
	si := shellExecuteInfo{fMask: seeMaskNoCloseProcess, lpVerb: verb, lpFile: file, lpParameters: params, nShow: 1}
	si.cbSize = uint32(unsafe.Sizeof(si))
	r, _, lastErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&si)))
	if r == 0 {
		if errno, ok := lastErr.(syscall.Errno); ok && int(errno) == errorCancelled {
			return errorCancelled, nil
		}
		return 0, fmt.Errorf("ShellExecuteEx: %v", lastErr)
	}
	if si.hProcess == 0 {
		return 0, fmt.Errorf("elevation returned no process handle")
	}
	defer procCloseHandle.Call(si.hProcess)
	procWaitForSingleObject.Call(si.hProcess, uintptr(0xFFFFFFFF))
	var code uint32
	procGetExitCodeProcess.Call(si.hProcess, uintptr(unsafe.Pointer(&code)))
	return int(code), nil
}

// system32 resolves a tool absolutely - the elevated helper and the restart
// must not depend on whatever PATH the launching shell had.
func system32(tool string) string {
	if windir := os.Getenv("WINDIR"); windir != "" {
		return filepath.Join(windir, "System32", tool)
	}
	return tool
}

func restartWindows() {
	cmd := exec.Command(system32("shutdown.exe"), "/r", "/t", "3")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	if err := cmd.Start(); err != nil {
		fatal(uiTextWith("fatal.whp.restart", map[string]string{"error": err.Error()}))
	}
	excuseExitBeforeBoot(false)
	os.Exit(0)
}

// ensureWHP walks the user through switching the hypervisor on. Returns only
// when WHPX is usable; every other path explains itself and exits.
func ensureWHP(cfg *config) {
	// One gate before everything: an emulated x64 launcher on ARM64 Windows
	// cannot even load WinHvPlatform.dll, so the WHPX check below reads as
	// "virtualization disabled" and the machine gets taken through a feature
	// enable, a reboot, and firmware advice (VT-x/SVM) that does not exist on
	// ARM. Tell the truth instead and stop here.
	if reason := hostArchUnsupportedReason(); reason != "" {
		fatal(reason)
	}
	marker := filepath.Join(cfg.hostDir, whpRequestedFilename)
	uptimeMs, _, _ := procGetTickCount64.Call()
	bootTime := time.Now().Add(-time.Duration(uptimeMs) * time.Millisecond)
	switch whpNextStep(cfg.hostDir, whpPresent(), bootTime) {
	case whpReady:
		return
	case whpFirmwareDisabled:
		// The feature was enabled on an earlier run and the machine has
		// rebooted since without the hypervisor appearing: dism did its part
		// and firmware is the blocker.
		fatal(uiText("fatal.whp.firmware"))
	case whpRestartPending:
		if msgBox(uiText("setup.whp.restart_pending"), mbYesNo|mbIconQuestion) == idYes {
			restartWindows()
		}
		excuseExitBeforeBoot(false)
		os.Exit(0)
	}
	if msgBox(uiText("setup.whp.confirm"), mbOkCancel|mbIconInfo) != idOk {
		excuseExitBeforeBoot(false)
		os.Exit(0)
	}
	logf("enabling WHP (elevated dism)")
	// dism can take a minute or two; without a window the app looks hung.
	ui := getUI()
	ui.setStatus("%s", uiText("status.enabling_whp"))
	code, err := runElevated("-enable-whp")
	if err != nil {
		fatal(uiTextWith("fatal.whp.enable", map[string]string{"error": err.Error()}))
	}
	if code == errorCancelled {
		fatal(uiText("fatal.whp.declined"))
	}
	if code != 0 && code != dismRebootRequired {
		fatal(uiTextWith("fatal.whp.failed", map[string]string{"code": fmt.Sprint(code)}))
	}
	if err := os.WriteFile(marker, []byte(time.Now().Format(time.RFC3339)+"\n"), 0o644); err != nil {
		fatal(uiTextWith("fatal.whp.record", map[string]string{"error": err.Error()}))
	}
	logf("WHP enable requested (dism exit %d)", code)
	if code == 0 && whpPresent() {
		_ = os.Remove(marker)
		return
	}
	if msgBox(uiText("setup.whp.restart_now"), mbYesNo|mbIconQuestion) == idYes {
		restartWindows()
	}
	excuseExitBeforeBoot(false)
	os.Exit(0)
}

// ensureRuntime downloads and unpacks the portable WINQ-EMU tree on first run.
// Same trust chain as the image: fetched from the release, SHA256-verified.
func ensureRuntime(cfg *config, release, sumsSHA256 string) (_ string, result error) {
	if err := checkSetupCancelled(); err != nil {
		return "", err
	}
	root := filepath.Join(cfg.dir, "runtime")
	// A matching installed receipt needs no checksum request at boot.
	if receipt, ok := readRuntimeReceipt(root); ok && runtimeReceiptMatches(root, release, sumsSHA256, receipt.ArchiveSHA256) {
		return root, nil
	}
	ui := getUI()
	client := newDownloadClient()
	sums, err := releaseSumsForConfig(cfg, client, release, sumsSHA256)
	if err != nil {
		return "", fmt.Errorf("authenticating SHA256SUMS: %w", err)
	}
	archiveSHA := sums[runtimeZip]
	if !validSHA256(archiveSHA) {
		return "", fmt.Errorf("release manifest has no valid SHA256 for %s", runtimeZip)
	}
	if runtimeReceiptMatches(root, release, sumsSHA256, archiveSHA) {
		return root, nil
	}
	if runtimeArchiveMatches(root, archiveSHA) {
		sourceCfg := *cfg
		sourceCfg.guestDir = filepath.Join(root, ".manifest-source")
		data, _, err := resolveGuestManifest(&sourceCfg, client, release, sumsSHA256, !payloadIsLocal(cfg, sumsSHA256))
		if err != nil {
			return "", err
		}
		if err := writeUpdateFile(filepath.Join(root, "SHA256SUMS"), data); err != nil {
			return "", err
		}
		// Same archive under a new release: adopt the new release identity
		// instead of downloading and unpacking identical bytes.
		if err := writeRuntimeReceipt(root, release, sumsSHA256, archiveSHA); err != nil {
			return "", fmt.Errorf("recording runtime release: %w", err)
		}
		logf("runtime archive unchanged in %s; kept the installed runtime", releaseVersion(release))
		return root, nil
	}
	executable := filepath.Join(root, "bin", "qemu-system-x86_64w.exe")
	_, executableErr := os.Stat(executable)
	_, receiptErr := os.Stat(filepath.Join(root, runtimeReceiptFilename))
	if executableErr == nil && os.IsNotExist(receiptErr) {
		// Migrate the runtime installed by v0.0.6 and earlier. It came from the
		// same authenticated archive, but those launchers did not retain a
		// receipt for future release comparisons.
		if err := writeRuntimeReceipt(root, legacyRuntimeRelease, legacyRuntimeManifest, legacyRuntimeArchive); err != nil {
			return "", err
		}
		if normalizedRelease(release) == legacyRuntimeRelease &&
			normalizedSHA256(sumsSHA256) == legacyRuntimeManifest && archiveSHA == legacyRuntimeArchive {
			return root, nil
		}
	}
	updating := executableErr == nil
	zipPath := filepath.Join(cfg.dir, runtimeZip)
	removeZip := true
	if payloadIsLocal(cfg, sumsSHA256) {
		zipPath = filepath.Join(portablePayloadDirectory(cfg.payloadDir, sumsSHA256), runtimeZip)
		removeZip = false
		if cfg.portable {
			ui.setStatus("%s", uiText("status.checking_portable_runtime"))
		} else {
			ui.setStatus("%s", uiTextWith("status.checking_cached_file", map[string]string{"file": runtimeZip}))
		}
		phase := startSetupPhase("graphics engine check")
		ok, err := verifyFileSHA256(zipPath, sums[runtimeZip], ui.setProgress)
		phase.end(err)
		if err != nil {
			return "", fmt.Errorf("checking %s: %w", runtimeZip, err)
		}
		if !ok {
			return "", fmt.Errorf("checksum mismatch for %s", runtimeZip)
		}
	} else {
		phase := startSetupPhase("graphics engine download")
		err := ensureVerifiedDownload(client, normalizedRelease(release)+"/"+runtimeZip, zipPath,
			archiveSHA, uiText("status.downloading_runtime"), ui)
		phase.end(err)
		if err != nil {
			return "", fmt.Errorf("preparing %s: %w", runtimeZip, err)
		}
	}
	ui.setStatus("%s", uiText("status.unpacking_runtime"))
	phase := startSetupPhase("graphics engine unpack")
	defer func() { phase.end(result) }()
	tmp := root + ".part"
	if updating {
		tmp = root + ".next"
	}
	os.RemoveAll(tmp)
	if err := unzipTree(zipPath, tmp, ui); err != nil {
		os.RemoveAll(tmp)
		// Keep the verified archive after cancellation, low space, or a file
		// lock. The next attempt rechecks its hash and can unpack it locally.
		return "", fmt.Errorf("unpacking %s: %w", runtimeZip, err)
	}
	runtimeCfg := *cfg
	runtimeCfg.guestDir = tmp
	if _, err := cacheGuestSums(&runtimeCfg, client, release, sumsSHA256, false); err != nil {
		_ = os.RemoveAll(tmp)
		return "", err
	}
	if err := writeRuntimeReceipt(tmp, release, sumsSHA256, archiveSHA); err != nil {
		os.RemoveAll(tmp)
		return "", fmt.Errorf("recording runtime install: %w", err)
	}
	if updating {
		if err := recordPayloadUpdate(cfg.dir, releaseVersion(release), false, true); err != nil {
			return "", fmt.Errorf("recording runtime rollback state: %w", err)
		}
		if err := publishDirectoryUpdate(root, tmp, root+".previous"); err != nil {
			// Keep the rollback record in case publication moved the old tree
			// before failing. Recovery reconciles it on the next launch.
			return "", err
		}
		if removeZip {
			os.Remove(zipPath)
		}
		return root, nil
	}
	os.RemoveAll(root)
	// Defender (and indexers) briefly hold handles on freshly unpacked
	// binaries, failing the directory rename with access-denied - it happened
	// on hardware on the first try. Retry over a few seconds.
	var renameErr error
	for attempt := 0; attempt < 15; attempt++ {
		if err := checkSetupCancelled(); err != nil {
			os.RemoveAll(tmp)
			return "", err
		}
		if renameErr = os.Rename(tmp, root); renameErr == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if renameErr != nil {
		return "", renameErr
	}
	if removeZip {
		os.Remove(zipPath)
	}
	return root, nil
}

func unzipTree(src, dest string, ui *progressUI) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	var total, done int64
	for _, f := range r.File {
		if err := checkSetupCancelled(); err != nil {
			return err
		}
		total += int64(f.UncompressedSize64)
	}
	if total <= 0 || total > maxGuestArtifactBytes {
		return fmt.Errorf("unsupported runtime unpack size")
	}
	if err := os.MkdirAll(dest, 0700); err != nil {
		return err
	}
	if err := requireDiskSpace(dest, total+diskSpaceReserve); err != nil {
		return err
	}
	for _, f := range r.File {
		name := filepath.Clean(f.Name)
		if name == "." || strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			continue
		}
		path := filepath.Join(dest, name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(path)
		if err != nil {
			in.Close()
			return err
		}
		n, err := io.Copy(out, setupReader{r: in})
		in.Close()
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		done += n
		ui.setProgress(done, total)
	}
	return nil
}
