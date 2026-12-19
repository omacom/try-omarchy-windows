package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Keep the original failure in shell.log before a fallback truncates stderr.
// Limit the tail so a noisy failed runtime cannot flood the launcher log.
func qemuStartupFailureTail(vmDir string) string {
	f, err := os.Open(filepath.Join(vmDir, "qemu-stderr.log"))
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	const limit = 16 * 1024
	start := max(int64(0), info.Size()-limit)
	data, err := io.ReadAll(io.NewSectionReader(f, start, limit))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// buildQemuArgs selects the native runtime devices and private controls.
// Rendering follows scripts/launch-omarchy.ps1: GPU mode is WINQ-EMU's stack (patched WHPX survives -cpu host;
// virtio-vga-gl IS the VGA device, so no -vga none), CPU mode is stock QEMU
// with the fastest flags upstream WHPX survives (any XSAVE/AVX feature panics
// the guest kernel) and the mandatory -vga none for virtio-gpu-pci.
func buildQemuArgs(cfg *config, cmdline string) []string {
	vm := cfg.vmDir
	args := []string{}
	if pinchEnabled(cfg) {
		args = append(args, "-device", pinchDevice)
	}
	// Guest RAM is sized to the machine (pickGuestMem + the memory ladder);
	// hostmem for GPU blob resources scales with it.
	mem := fmt.Sprintf("%dM", cfg.memMiB)
	hostmem := gpuHostMem(cfg.memMiB, cfg.hostTotalMiB)
	smp := fmt.Sprint(cfg.cpus)
	if cfg.cpus <= 0 {
		smp = fmt.Sprint(minimumAutoGuestCPUs)
	}
	machine := "q35,accel=whpx"
	if cfg.irqchipOff {
		machine += ",kernel-irqchip=off"
	}
	if cfg.useGpu {
		args = append(args,
			"-machine", machine, "-cpu", "host", "-smp", smp, "-m", mem,
			"-device", displayDevice(cfg, hostmem),
			// The guest cursor is visible in the QEMU profile. Forcing SDL's host
			// cursor as well produces two pointers that separate during motion.
			// Keep only the guest cursor unless the diagnostic fallback is set.
			// window-close=off: the X must not hard-kill a running OS; the
			// close guard intercepts the click and confirms + shuts down
			// gracefully instead (closeguard.go).
			"-display", sdlDisplay(true, cfg.hostCursor),
			"-serial", "file:"+filepath.Join(vm, "serial-gpu.log"),
		)
	} else {
		args = append(args,
			"-machine", machine, "-cpu", "qemu64,+ssse3,+sse4.1,+sse4.2,+popcnt,+aes",
			"-smp", smp, "-m", mem,
			"-vga", "none", "-device", displayDevice(cfg, hostmem),
			"-display", sdlDisplay(false, cfg.hostCursor),
			"-serial", "file:"+filepath.Join(vm, "serial.log"),
		)
	}
	// The guest tunes its desktop to the rendering path: on llvmpipe every
	// animation frame is CPU time, so the image turns animations off unless
	// the user's own config turns them back on.
	render := "gpu"
	if !cfg.useGpu {
		render = "cpu"
	}
	appendLine := cmdline + " tryomarchy.render=" + render
	if curtainActive() {
		appendLine += " tryomarchy.curtain=1"
	}
	args = append(args,
		// werror=stop: a failed write (in practice a full Windows drive)
		// pauses the guest and is retried on resume. QEMU's default only
		// pauses for ENOSPC, which its Windows file backend never reports,
		// so the guest would get I/O errors on its root filesystem instead.
		"-drive", "file="+qemuOptionValue(cfg.disk)+",format="+cfg.diskFormat+",if=virtio,werror=stop",
	)
	if cfg.compatOverlayPath != "" {
		args = append(args,
			"-drive", "id=compat0,file="+qemuOptionValue(cfg.compatOverlayPath)+",format=raw,readonly=on,if=none",
			"-device", "virtio-blk-pci,drive=compat0,serial=tryomarchy-compat,addr=0x1c",
		)
	}
	if cfg.kernelModulesPath != "" {
		args = append(args,
			"-drive", "id=kmods0,file="+qemuOptionValue(cfg.kernelModulesPath)+",format=raw,readonly=on,if=none",
			"-device", "virtio-blk-pci,drive=kmods0,serial=tryomarchy-kmods,addr=0x1d",
		)
	}
	args = append(args,
		"-kernel", filepath.Join(cfg.guestDir, "vmlinuz-linux"),
		"-initrd", filepath.Join(cfg.guestDir, "initramfs-linux.img"),
		"-append", appendLine,
		"-device", "virtio-keyboard-pci",
	)
	args = append(args, tabletDevices(cfg)...)
	args = append(args,
		// No option ROM: the guest boots its kernel directly, and iPXE would
		// only print its banner on the display.
		"-device", "virtio-net-pci,netdev=n0,romfile=", "-netdev", netdevArg(cfg.forwards),
		"-device", "virtio-rng-pci",
		// The camera bridge needs a bulk channel the host can write without
		// going through slirp. The launcher listens on a loopback address
		// guests cannot reach (qemuBridgeHost) and QEMU connects to it, with
		// reconnect so QEMU rejoins if the launcher restarts. The guest reads
		// the virtio port named dev.tryomarchy.camera.
		//
		// reconnect-ms, not the older reconnect: QEMU deprecated reconnect in
		// 9.2 and dropped it afterwards, and every runtime this app runs (the
		// bundled WINQ-EMU build and the QEMU 11 stock fallback) rejects it
		// with "Invalid parameter 'reconnect'", which killed QEMU at startup
		// before the guest ever booted.
		"-chardev", qemuBridgeChardev("cam0", cameraPort),
		"-device", "virtio-serial-pci,id=virtioserial0",
		"-device", "virtserialport,chardev=cam0,name=dev.tryomarchy.camera",
		// The guest's virtio port is root-only. The host sends only bounded
		// responses to a matching request; enrollment remains opt-in through
		// guest sudo.
		"-chardev", qemuBridgeChardev("hello0", helloBridgePort),
		"-device", "virtserialport,chardev=hello0,name=dev.tryomarchy.authentication",
		// The q35 root bus cannot hotplug a PCIe controller. USB devices
		// attach to this controller after the guest has started.
		"-device", "qemu-xhci,id="+usbControllerID,
		// The guest must not sleep: a suspended VM leaves the window frozen
		// with no way back from the keyboard, and Omarchy's power menu
		// offers suspend whenever the kernel advertises it. With S3 and S4
		// off the kernel reports no such state and systemd refuses cleanly.
		"-global", "ICH9-LPC.disable_s3=1", "-global", "ICH9-LPC.disable_s4=1",
		// The backend must be explicit: with no audiodev the guest's PipeWire
		// stalls on virtio-snd control messages and the whole session hangs.
		// cfg.audio is sdl normally, with dsound and none fallbacks when
		// the host cannot initialize audio.
		"-audiodev", audioBackendOptions(cfg.audio, cfg.desktop.MicrophoneDisabled, cfg.audioRates),
		"-device", "virtio-sound-pci,audiodev=snd",
		"-D", filepath.Join(vm, "qemu.log"),
		// In-guest reboot/poweroff wedges upstream WHPX (vCPUs never return
		// from system reset). Exit instead; the supervisor relaunches on reset.
		"-no-reboot",
		"-name", appTitle,
	)
	// Power holds its own Windows monitor across sleep. Tools, forwarding and
	// supervisor controls stay available even when automatic resume fails.
	for _, role := range platformQMPControlRoles() {
		args = append(args, "-qmp", "unix:"+qemuOptionValue(filepath.Join(cfg.qmpDir, qmpControlName(role)))+",server=on,wait=off")
	}
	if cfg.followHostTimeZone {
		args = append(args, "-chardev", fmt.Sprintf("socket,id=timezone0,host=127.0.0.1,port=%d,reconnect-ms=1000", timeZoneBridgePort), "-device", "virtserialport,chardev=timezone0,name=dev.tryomarchy.timezone")
	}
	if cfg.audio == "sdl" && audioRuntimeSupportsLiveRouting(cfg.qemu) {
		args = append(args,
			"-chardev", qemuBridgeChardev("audio0", audioBridgePort),
			"-device", "virtserialport,chardev=audio0,name=dev.tryomarchy.audio",
		)
	}
	// The bundled r19 runtime replaces reported free pages with demand-zero
	// Windows backing before acknowledging Linux. Earlier Windows QEMU builds
	// cannot discard these pages and spam errors when reporting is enabled.
	if runtimeHasPatch(cfg.qemu, "patches/qemu/0015-reclaim-free-guest-pages-on-whpx.patch") {
		args = append(args, "-device", "virtio-balloon-pci,free-page-reporting=on")
	}
	if cfg.share != "" {
		if cfg.supportsSharing {
			args = append(args, "-virtfs", "local,path="+qemuOptionValue(cfg.share)+",mount_tag=hostshare,security_model=none")
		}
		// Stock QEMU for Windows ships no virtio-9p. main() selects the bundled
		// runtime when possible and otherwise tells the user before continuing.
	}
	if cfg.fullscreen {
		args = append(args, "-full-screen")
	}
	return args
}

// QEMU's structured option parser uses commas as separators and represents a
// literal comma as two commas. Paths are already separate argv values, but a
// folder such as C:\Work,Notes still needs this option-level escaping.
func qemuOptionValue(value string) string {
	return strings.ReplaceAll(value, ",", ",,")
}

// nestedVirtRefused reports whether the current attempt's QEMU died because
// the host advertised nested virtualization and then refused to enable it
// for the partition (hr=80370302 on Meteor Lake laptops and hosts running
// the full Hyper-V feature set). QEMU only asks for it with the kernel
// irqchip, so the retry with kernel-irqchip=off sidesteps the request. The
// source-built runtime also downgrades this to a warning with different
// wording, so a patched runtime never matches here.
func nestedVirtRefused(cfg *config) bool {
	data, err := os.ReadFile(filepath.Join(cfg.vmDir, "qemu-stderr.log"))
	return err == nil && bytes.Contains(data, []byte("Failed to enable nested virtualization"))
}

// audioUnavailable distinguishes a missing audio device from unrelated
// startup failures. Retrying every failure without audio used to consume a
// fallback attempt even when the real problem was memory or graphics.
func audioUnavailable(cfg *config) bool {
	data, err := os.ReadFile(filepath.Join(cfg.vmDir, "qemu-stderr.log"))
	if err != nil {
		return false
	}
	message := bytes.ToLower(data)
	return bytes.Contains(message, []byte("dsound:")) ||
		bytes.Contains(message, []byte("directsound")) ||
		bytes.Contains(message, []byte("dsound audio driver")) ||
		bytes.Contains(message, []byte("sdl failed to initialize audio subsystem")) ||
		bytes.Contains(message, []byte("sdl_openaudiodevice for playback failed")) ||
		bytes.Contains(message, []byte("sdl_openaudiodevice for recording failed")) ||
		bytes.Contains(message, []byte("sdl audio driver"))
}

func sdlDisplay(gpu, hostCursor bool) string {
	gl := "off"
	if gpu {
		gl = "on"
	}
	cursor := "off"
	if hostCursor {
		cursor = "on"
	}
	return "sdl,gl=" + gl + ",show-cursor=" + cursor + ",window-close=off"
}

// prepareDisk gives the guest its writable disk: a sparse copy of the factory
// rootfs, extended to the spec's expanded size (the NTFS sparse-file trick from
// jorge's fork - the file reads as 24 GiB without occupying it). The copy takes
// a minute or two, so it gets the same progress window the download uses -
// launch must never look hung.
func prepareDisk(cfg *config, expandedMiB int64) error {
	if err := checkSetupCancelled(); err != nil {
		return err
	}
	expandedMiB, err := requestedDiskMiB(expandedMiB, cfg.diskGiB, cfg.portable)
	if err != nil {
		return err
	}
	expandedBytes := expandedMiB * 1024 * 1024
	if cfg.fresh && !cfg.portable {
		_, err := resetStandardDisk(cfg, expandedMiB)
		return err
	}
	if cfg.fresh && cfg.portable {
		return resetPortableDisk(cfg, expandedBytes)
	}
	if cfg.portable {
		return preparePortableDisk(cfg, expandedBytes)
	}
	if info, err := os.Lstat(cfg.disk); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("disk path is not a regular file: %s", cfg.disk)
		}
		if info.Size() >= expandedBytes {
			return nil
		}
		floor, err := installedFactoryFloor(cfg.guestDir)
		if err != nil {
			return err
		}
		if info.Size() < floor {
			return fmt.Errorf("existing disk is below its verified factory size; your disk has been kept. Use Start fresh or restore a backup")
		}
		// A smaller disk can be a complete guest from an older release whose
		// expanded size has since increased. Grow it in place and let the existing
		// systemd-growfs-root unit extend ext4 at boot. Replacing it with the
		// factory image here would silently discard the user's system and files.
		disk, err := os.OpenFile(cfg.disk, os.O_RDWR, 0)
		if err != nil {
			return fmt.Errorf("opening the existing writable disk: %w", err)
		}
		if err := setSparse(disk); err != nil {
			disk.Close()
			return fmt.Errorf("marking the existing writable disk sparse: %w", err)
		}
		if err := disk.Truncate(expandedBytes); err != nil {
			disk.Close()
			return fmt.Errorf("growing the existing writable disk: %w", err)
		}
		if err := disk.Sync(); err != nil {
			disk.Close()
			return fmt.Errorf("flushing the expanded writable disk: %w", err)
		}
		if err := disk.Close(); err != nil {
			return fmt.Errorf("closing the expanded writable disk: %w", err)
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := ensureInstalledFactory(cfg); err != nil {
		return err
	}
	tmp := cfg.disk + ".part"
	if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing stale disk staging file: %w", err)
	}
	src, err := os.Open(filepath.Join(cfg.guestDir, "rootfs.ext4"))
	if err != nil {
		return err
	}
	defer src.Close()
	allocated, err := allocatedFileBytes(filepath.Join(cfg.guestDir, "rootfs.ext4"))
	if err != nil {
		return fmt.Errorf("measuring the factory disk: %w", err)
	}
	if allocated > (1<<63-1)-diskSpaceReserve {
		return fmt.Errorf("factory disk allocation is too large")
	}
	if err := requireDiskSpace(cfg.vmDir, allocated+diskSpaceReserve); err != nil {
		return fmt.Errorf("preflighting writable disk storage: %w", err)
	}
	dst, err := os.Create(tmp)
	if err != nil {
		return err
	}
	complete := false
	defer func() {
		if !complete {
			dst.Close()
			os.Remove(tmp)
		}
	}()
	if err := setSparse(dst); err != nil {
		return fmt.Errorf("marking disk sparse: %w", err)
	}
	ui := getUI()
	ui.setStatus("%s", uiText("status.preparing_disk"))
	st, err := src.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Size() > expandedBytes {
		return fmt.Errorf("factory image does not fit the requested disk capacity")
	}
	phase := startSetupPhase("writable disk copy")
	err = sparseCopy(dst, src, st.Size(), ui)
	if err == nil {
		err = dst.Truncate(expandedBytes)
	}
	phase.end(err)
	if err != nil {
		return err
	}
	// Windows may still be writing gigabytes of the copy from its cache.
	ui.setStatus("%s", uiText("status.saving_disk"))
	phase = startSetupPhase("writable disk flush")
	err = dst.Sync()
	phase.end(err)
	if err != nil {
		return err
	}
	if err := dst.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, cfg.disk); err != nil {
		return err
	}
	complete = true
	recordDiskCompatApplied(cfg)
	return nil
}

// preparePortableDisk publishes a compact QCOW2 overlay through a sibling
// staging file. Its backing path is relative so drive-letter changes do not
// break it, and an interrupted creation never appears under the final name.
func preparePortableDisk(cfg *config, expandedBytes int64) error {
	if info, err := os.Lstat(cfg.disk); err == nil {
		dir := cfg.dir
		if dir == "" {
			dir = filepath.Dir(cfg.vmDir)
		}
		disk, inspectErr := inspectInstallationDisk(dir)
		if inspectErr == nil && disk.Format == "qcow2" {
			return growPortableDisk(dir, disk, expandedBytes)
		}
		if inspectErr != nil && info.Size() >= qcow2HeaderSize {
			return inspectErr
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	if err := ensureInstalledFactory(cfg); err != nil {
		return err
	}
	backing := filepath.ToSlash(filepath.Join("..", "guest", "rootfs.ext4"))
	backingSHA256, ok := installReceiptArtifactSHA256(cfg.guestDir, "rootfs.ext4")
	if !ok {
		return fmt.Errorf("verified factory disk identity is missing")
	}
	ok, err := qcow2OverlayMatches(cfg.disk, backing, expandedBytes)
	if err != nil {
		return err
	}
	if ok {
		matches, err := portableBackingStateMatches(cfg.disk, backingSHA256)
		if err != nil {
			return err
		}
		if !matches {
			return fmt.Errorf("portable guest data belongs to a different factory image; restore the matching payload or start with -portable -fresh")
		}
		return nil
	}
	if info, statErr := os.Lstat(cfg.disk); statErr == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("disk path is not a regular file: %s", cfg.disk)
		}
		quarantine := fmt.Sprintf("%s.incomplete-%d", cfg.disk, time.Now().UnixNano())
		if err := os.Rename(cfg.disk, quarantine); err != nil {
			return fmt.Errorf("quarantining incomplete disk: %w", err)
		}
	} else if !os.IsNotExist(statErr) {
		return statErr
	}
	tmp := cfg.disk + ".part"
	if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing stale disk staging file: %w", err)
	}
	if err := createQcow2Overlay(tmp, backing, expandedBytes); err != nil {
		return fmt.Errorf("creating compact USB disk: %w", err)
	}
	published := false
	defer func() {
		if !published {
			os.Remove(tmp)
		}
	}()
	if err := checkSetupCancelled(); err != nil {
		return err
	}
	// Publish the authenticated backing identity first. If setup is interrupted
	// before the QCOW2 rename, the harmless sidecar is reused on the next
	// attempt. Publishing the disk first would leave a crash window where an
	// existing overlay had no safe way to identify its backing image.
	if err := writePortableBackingState(cfg.disk, backingSHA256); err != nil {
		return err
	}
	if err := renamePortableFileWithRetry(tmp, cfg.disk); err != nil {
		return err
	}
	published = true
	recordDiskCompatApplied(cfg)
	return nil
}

// Disabling input keeps playback while preventing the host recording device
// from being opened. QEMU exposes no recording stream to the guest.
func audioBackendOptions(backend string, microphoneDisabled bool, rates audioSampleRates) string {
	options := backend + ",id=snd"
	if backend == "sdl" {
		options += fmt.Sprintf(",out.frequency=%d", audioSampleRateOrFallback(rates.Output))
		if !microphoneDisabled {
			options += fmt.Sprintf(",in.frequency=%d", audioSampleRateOrFallback(rates.Input))
		}
	}
	if microphoneDisabled && backend != "none" {
		options += ",in.voices=0"
	}
	return options
}

const externalKeyboardHookPatch = "patches/qemu/0020-allow-external-sdl-keyboard-hook.patch"
const externalKeyboardHookEnv = "OMARCHY_SDL_EXTERNAL_KEYBOARD_HOOK"

func keyboardRuntimeSupportsExternalHook(qemu string) bool {
	return runtimeHasPatch(qemu, externalKeyboardHookPatch)
}

func keyboardEnvironment(env []string, enabled bool) []string {
	result := make([]string, 0, len(env)+1)
	for _, value := range env {
		if !strings.EqualFold(strings.SplitN(value, "=", 2)[0], externalKeyboardHookEnv) {
			result = append(result, value)
		}
	}
	if enabled {
		result = append(result, externalKeyboardHookEnv+"=1")
	}
	return result
}

// A runtime with this patch can create its display windows hidden and leave
// showing them to the launcher, so the boot curtain hides a window before it
// is ever on screen (boot_curtain_windows.go). A window the launcher has not
// shown heldWindowWait after QEMU starts handling window messages shows
// itself.
const heldWindowsPatch = "patches/qemu/0026-hold-sdl-windows-for-the-launcher.patch"
const heldWindowsEnv = "OMARCHY_SDL_HOLD_WINDOWS_MS"
const heldWindowWait = 10 * time.Second

func runtimeHoldsWindows(qemu string) bool {
	return runtimeHasPatch(qemu, heldWindowsPatch)
}

// A runtime with this patch also keeps a held window cloaked until it has
// presented a frame on screen at the window's size, so the curtain's lift
// shows the desktop at once instead of what the hidden window held
// (boot_curtain_windows.go).
const heldWindowFramePatch = "patches/qemu/0030-show-held-windows-with-their-first-frame.patch"

func runtimeShowsHeldWindowsWithFrame(qemu string) bool {
	return runtimeHasPatch(qemu, heldWindowFramePatch)
}

func heldWindowsEnvironment(env []string, enabled bool) []string {
	result := make([]string, 0, len(env)+1)
	for _, value := range env {
		if !strings.EqualFold(strings.SplitN(value, "=", 2)[0], heldWindowsEnv) {
			result = append(result, value)
		}
	}
	if enabled {
		result = append(result, fmt.Sprintf("%s=%d", heldWindowsEnv, heldWindowWait.Milliseconds()))
	}
	return result
}

const minimizeOnFocusLossEnv = "SDL_VIDEO_MINIMIZE_ON_FOCUS_LOSS"

// multiDisplayEnvironment keeps SDL2 from minimizing a fullscreen guest display
// when another guest display window takes focus (for example, All displays
// fullscreen across multiple Windows monitors). Single-display sessions keep
// SDL2's default focus-loss behavior.
func multiDisplayEnvironment(env []string, multiDisplay bool) []string {
	result := make([]string, 0, len(env)+1)
	for _, value := range env {
		if !strings.EqualFold(strings.SplitN(value, "=", 2)[0], minimizeOnFocusLossEnv) {
			result = append(result, value)
		}
	}
	if multiDisplay {
		result = append(result, minimizeOnFocusLossEnv+"=0")
	}
	return result
}
