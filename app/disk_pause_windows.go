//go:build windows

package main

import (
	"sync/atomic"
	"time"
)

// The guest pauses when a write to its disk fails (see diskPauseEvent). The
// supervisor records why here; the tray and the retry dialog read it, and ask
// the supervisor to continue the guest through diskResumeRequests.
var (
	diskPause          atomic.Int32
	diskResumeRequests = make(chan struct{}, 1)
	diskPauseDialog    atomic.Bool
)

const (
	mbRetryCancel = 0x05
	mbIconWarning = 0x30
	idRetry       = 4
)

func currentDiskPause() diskPauseKind { return diskPauseKind(diskPause.Load()) }

func clearDiskPause() { diskPause.Store(int32(diskPauseNone)) }

func hostDriveFull(dir string) bool {
	space, err := platformDiskVolumeSpace(dir)
	return err == nil && diskSpaceExhausted(space)
}

// reportDiskPause tells the user the guest is paused and how to continue.
func reportDiskPause(dir string, kind diskPauseKind) {
	diskPause.Store(int32(kind))
	title, message := uiText("tray.disk.paused_title"), uiText("tray.disk.paused")
	if kind == diskPauseWriteError {
		title, message = uiText("tray.disk.write_paused_title"), uiText("tray.disk.write_paused")
	}
	logf("%s", message)
	showTrayNotice(title, message)
	go offerDiskResume(dir)
}

// offerDiskResume asks whether to continue the paused guest, once at a time.
// The tray's Resume item opens it again after Cancel.
func offerDiskResume(dir string) {
	if !diskPauseDialog.CompareAndSwap(false, true) {
		return
	}
	defer diskPauseDialog.Store(false)
	for {
		kind := currentDiskPause()
		if kind == diskPauseNone {
			return
		}
		message := uiText("tray.disk.paused")
		if kind == diskPauseWriteError {
			message = uiText("tray.disk.write_paused")
		}
		if msgBox(message, mbRetryCancel|mbIconWarning) != idRetry {
			return
		}
		// The guest may have continued or shut down while the box was open.
		if currentDiskPause() == diskPauseNone {
			return
		}
		if currentDiskPause() == diskPauseFull {
			if space, err := platformDiskVolumeSpace(dir); err == nil && diskSpaceStillBlocked(space) {
				infoBox(uiTextWith("tray.disk.still_full", map[string]string{"available": formatGiB(space.available)}))
				continue
			}
		}
		select {
		case diskResumeRequests <- struct{}{}:
		default:
		}
		// The guest either continues or pauses again on the same write.
		// Give QEMU a moment to say which before asking again.
		for wait := 0; wait < 20 && currentDiskPause() != diskPauseNone; wait++ {
			time.Sleep(100 * time.Millisecond)
		}
		time.Sleep(time.Second)
	}
}
