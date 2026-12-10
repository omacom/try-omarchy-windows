//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

var procOpenProcess = kernel32.NewProc("OpenProcess")

const synchronizeProcess = 0x00100000

var (
	updateAvailable       atomic.Bool
	restartForUpdate      atomic.Bool
	intentionalUpdateQuit atomic.Bool
	updateDownloadNotice  updateDownloadNotices
	updateStagingGate     = make(chan struct{}, 1)
	backgroundUpdates     struct {
		sync.Mutex
		start  func()
		cancel context.CancelFunc
	}
)

// Installed users do no network work until the guest's readiness message has
// committed any prior transaction. Only one background job runs per launch.
func configureBackgroundUpdates(cfg *config, feed string, enabled bool, ownPayload *pinnedPayloadUpdate) func() {
	ctx, cancel := context.WithCancel(setupContext())
	snapshot := *cfg
	var once sync.Once
	start := func() {
		if !enabled && ownPayload == nil {
			return
		}
		once.Do(func() {
			go func() {
				runtime.LockOSThread()
				defer runtime.UnlockOSThread()
				thread, _, _ := kernel32.NewProc("GetCurrentThread").Call()
				priority := kernel32.NewProc("SetThreadPriority")
				if ok, _, _ := priority.Call(thread, 0x10000); ok != 0 {
					defer priority.Call(thread, 0x20000)
				}
				client := newDownloadClient()
				client.Transport = backgroundUpdateTransport{ctx: ctx, base: client.Transport}
				defer client.CloseIdleConnections()
				reportFailure := func(err error) {
					if ctx.Err() != nil {
						return
					}
					logf("background update staging skipped: %v", err)
					if errors.Is(err, errInsufficientDiskSpace) {
						showTrayNotice(uiText("update.notice.title"), uiTextWith("update.notice.space", map[string]string{"error": err.Error()}))
					} else if updateDownloadNotice.shouldShow(err) {
						showTrayNotice(uiText("update.notice.title"), uiText("update.notice.download_failed"))
					}
				}
				ready := func(version string) {
					updateAvailable.Store(true)
					showTrayNotice(uiText("update.notice.title"), uiTextWith("update.notice.ready", map[string]string{"version": version}))
					logf("update %s verified and staged for the next start", version)
				}
				if ownPayload == nil && feed == defaultUpdateURL && !updateCheckDue(snapshot.dir, time.Now()) {
					return
				}
				if ownPayload == nil {
					_ = recordUpdateCheck(snapshot.dir, time.Now())
				}
				_ = retryUpdateStaging(ctx, func() error {
					return withUpdateStaging(ctx, func() error {
						if installationUpdateReady(snapshot.dir) {
							return nil
						}
						root := updatePayloadRoot(snapshot.dir, snapshot.payloadDir, snapshot.portable)
						if ownPayload != nil {
							if err := stagePinnedPayloadUpdate(ctx, client, snapshot.dir, root, *ownPayload); err != nil {
								return err
							}
							if failedUpdateVersion(snapshot.dir) != currentVersion {
								ready(currentVersion)
							}
							return nil
						}
						// Re-read settings before every retry, even when the
						// first attempt recorded the daily check already.
						prefs, err := loadDesktopPreferences(snapshot.dir)
						if err != nil {
							return err
						}
						if prefs.AutomaticUpdatesDisabled {
							return nil
						}
						key, err := updatePublicKey()
						if err != nil {
							return err
						}
						_, digest, _ := installReceiptIdentity(snapshot.guestDir)
						if snapshot.portable {
							logf("%s", uiText("status.preparing_portable_update"))
						}
						manifest, err := stageSignedUpdate(ctx, client, feed, snapshot.dir, root, currentVersion, digest, key)
						if err != nil {
							return err
						}
						if manifest != nil {
							ready(manifest.Version)
						}
						return nil
					})
				}, reportFailure, sleepWithContext)
			}()
		})
	}
	backgroundUpdates.Lock()
	backgroundUpdates.start, backgroundUpdates.cancel = start, cancel
	backgroundUpdates.Unlock()
	return cancel
}

// Readiness belongs to this installation, even when another configuration in
// the process has previously completed staging.
func installationUpdateReady(dir string) bool {
	if !updateAvailable.Load() {
		return false
	}
	marker, err := os.ReadFile(filepath.Join(launcherUpdateDir(dir), stagedUpdateFilename))
	if err != nil {
		return false
	}
	_, valid := parseReleaseVersion(string(marker))
	return valid
}

// Folder installs and network attempts share the same payload cache and marker.
func withUpdateStaging(ctx context.Context, stage func() error) error {
	select {
	case updateStagingGate <- struct{}{}:
		defer func() { <-updateStagingGate }()
		if err := ctx.Err(); err != nil {
			return err
		}
		return stage()
	case <-ctx.Done():
		return ctx.Err()
	}
}

func startReadyUpdateCheck() {
	backgroundUpdates.Lock()
	start := backgroundUpdates.start
	backgroundUpdates.Unlock()
	if start != nil {
		start()
	}
}

func cancelBackgroundUpdate() {
	backgroundUpdates.Lock()
	cancel := backgroundUpdates.cancel
	backgroundUpdates.Unlock()
	if cancel != nil {
		cancel()
	}
}

func startStagedLauncherUpdate(cfg *config, manifest *updateManifest, restartArgs []string) (bool, error) {
	getUI().setStatus("%s", uiTextWith("status.updating_launcher", map[string]string{"version": manifest.Version}))
	encodedArgs, err := encodeRestartArgs(restartArgs)
	if err != nil {
		return false, err
	}
	state := &launcherUpdateState{Schema: updateStateVersion, Version: manifest.Version,
		SHA256: manifest.Launcher.SHA256, Portable: cfg.portable, ManifestSHA256: manifest.ManifestSHA256}
	if err := writeLauncherUpdateState(cfg.dir, state); err != nil {
		return false, err
	}
	cmd := exec.Command(stagedLauncherPath(cfg.dir, manifest.Version), "-dir", cfg.dir,
		"-apply-launcher-update", "-update-wait-pid", strconv.Itoa(os.Getpid()), "-update-restart-args", encodedArgs)
	if err := cmd.Start(); err != nil {
		_ = clearLauncherUpdateMarker(cfg.dir)
		return false, err
	}
	_ = cmd.Process.Release()
	return true, nil
}

func applyLauncherUpdate(dir string, waitPID int, encodedArgs string, rollback bool) error {
	if waitPID <= 0 {
		return fmt.Errorf("invalid update parent process")
	}
	args, err := decodeRestartArgs(encodedArgs)
	if err != nil {
		return fmt.Errorf("decode restart arguments: %w", err)
	}
	waitForProcess(waitPID)
	self, err := os.Executable()
	if err != nil {
		return err
	}
	state, err := readLauncherUpdateState(dir)
	if err != nil {
		return err
	}
	if state == nil {
		return fmt.Errorf("pending update state is missing")
	}
	portable := state.Portable
	target, err := launcherUpdateTarget(dir, portable)
	if err != nil {
		return err
	}
	if rollback {
		if err := copyLauncher(self, target, replaceLauncher); err != nil {
			return fmt.Errorf("restore previous launcher: %w", err)
		}
		// This process is running from the previous-launcher backup, so Windows
		// will not let us delete that file until it exits. Removing the marker is
		// enough to make the restored launcher authoritative; a later successful
		// update cleans the old backup.
		if err := clearLauncherUpdateMarker(dir); err != nil {
			return err
		}
	} else {
		state, err := readLauncherUpdateState(dir)
		if err != nil {
			return fmt.Errorf("read pending update state: %w", err)
		}
		if state == nil {
			return fmt.Errorf("pending update state is missing")
		}
		if ok, err := verifyFileSHA256(self, state.SHA256, nil); err != nil || !ok {
			return fmt.Errorf("staged launcher authentication failed")
		}
		if _, err := os.Stat(target); err == nil {
			if err := copyLauncher(target, previousLauncherPath(dir), replaceLauncher); err != nil {
				return fmt.Errorf("back up launcher: %w", err)
			}
			state.HasPrevious = true
		}
		// Commit the rollback marker before replacing the working launcher. A
		// power loss after the replacement must still leave enough information
		// for the new launcher to restore the previous signed executable.
		if err := writeLauncherUpdateState(dir, state); err != nil {
			return err
		}
		if err := copyLauncher(self, target, replaceLauncher); err != nil {
			if state.HasPrevious {
				_ = copyLauncher(previousLauncherPath(dir), target, replaceLauncher)
			}
			_ = clearLauncherUpdateMarker(dir)
			return err
		}
	}
	cmd := exec.Command(target, args...)
	if err := cmd.Start(); err != nil {
		if !rollback {
			_ = copyLauncher(previousLauncherPath(dir), target, replaceLauncher)
		}
		return fmt.Errorf("restart updated launcher: %w", err)
	}
	return nil
}

func recoverLauncherUpdate(dir, encodedArgs string) (bool, error) {
	state, err := readLauncherUpdateState(dir)
	if err != nil {
		// A damaged local state file must not brick an otherwise working app.
		_ = clearLauncherUpdateState(dir)
		return false, err
	}
	if state == nil || state.Version != currentVersion {
		return false, nil
	}
	if !state.Started || state.Interrupted {
		state.Started = true
		state.Interrupted = false
		return false, writeLauncherUpdateState(dir, state)
	}
	if !state.HasPrevious {
		_ = clearLauncherUpdateState(dir)
		return false, nil
	}
	recordFailedUpdate(dir, state.Version)
	_ = removeUpdateFile(filepath.Join(launcherUpdateDir(dir), stagedUpdateFilename))
	previous := previousLauncherPath(dir)
	cmd := exec.Command(previous,
		"-dir", dir,
		"-apply-launcher-rollback",
		"-update-wait-pid", strconv.Itoa(os.Getpid()),
		"-update-restart-args", encodedArgs,
	)
	if err := cmd.Start(); err != nil {
		return false, err
	}
	return true, nil
}

func commitLauncherUpdate(dir string) {
	state, err := readLauncherUpdateState(dir)
	if err != nil || state == nil || state.Version != currentVersion {
		return
	}
	if err := clearLauncherUpdateMarker(dir); err != nil {
		logf("clearing successful launcher update: %v", err)
		return
	}
	_ = removeUpdateFile(filepath.Join(launcherUpdateDir(dir), stagedUpdateFilename))
	_ = os.RemoveAll(filepath.Join(launcherUpdateDir(dir), currentVersion))
	logf("launcher update %s confirmed after healthy boot", currentVersion)
}

var processWaitFallbackDelay = 2 * time.Second

func waitForProcess(pid int) {
	handle, _, _ := procOpenProcess.Call(synchronizeProcess, 0, uintptr(uint32(pid)))
	if handle == 0 {
		if processWaitFallbackDelay > 0 {
			time.Sleep(processWaitFallbackDelay)
		}
		return
	}
	defer procCloseHandle.Call(handle)
	procWaitForSingleObject.Call(handle, uintptr(0xFFFFFFFF))
}

func pruneCommittedUpdatePayloads(cfg *config) {
	if state, err := readPayloadUpdateState(cfg.dir); err != nil || state != nil {
		return
	}
	_, active, ok := installReceiptIdentity(cfg.guestDir)
	if !ok {
		return
	}
	var stagedKeep []string
	if data, err := os.ReadFile(filepath.Join(launcherUpdateDir(cfg.dir), stagedUpdateFilename)); err == nil {
		version := string(data)
		if version != "" && version != currentVersion {
			if key, err := updatePublicKey(); err == nil {
				if manifest, err := readStagedManifest(cfg.dir, version, key); err == nil && validSHA256(manifest.ManifestSHA256) {
					stagedKeep = append(stagedKeep, manifest.ManifestSHA256)
				}
			}
		}
	}
	root := updatePayloadRoot(cfg.dir, cfg.payloadDir, cfg.portable)
	if cfg.portable {
		_, previous, _ := installReceiptIdentity(filepath.Join(cfg.dir, "guest.previous"))
		_, runtimeActive, _ := runtimeReceiptIdentity(filepath.Join(cfg.dir, "runtime"))
		_, runtimePrevious, _ := runtimeReceiptIdentity(filepath.Join(cfg.dir, "runtime.previous"))
		retained := append([]string{runtimeActive, runtimePrevious}, stagedKeep...)
		if err := pruneUpdatePayloads(root, active, previous, retained...); err != nil {
			logf("pruning superseded update payloads: %v", err)
		}
	} else {
		// Standard installs keep their active files in guest/ and runtime/ and
		// rollback copies in guest.previous/ and runtime.previous/, so the
		// staging cache under updates/payloads can be reclaimed once committed
		// (preserving any newly staged update awaiting restart).
		if err := pruneUpdatePayloads(root, "", "", stagedKeep...); err != nil {
			logf("pruning committed update payloads: %v", err)
		}
	}
	// Payload-only updates use the same ready marker but need no launcher helper.
	if data, err := os.ReadFile(filepath.Join(launcherUpdateDir(cfg.dir), stagedUpdateFilename)); err == nil && string(data) == currentVersion {
		_ = removeUpdateFile(filepath.Join(launcherUpdateDir(cfg.dir), stagedUpdateFilename))
	}
}
