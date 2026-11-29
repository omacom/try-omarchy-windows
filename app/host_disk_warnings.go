package main

import (
	"encoding/json"
	"strings"
)

type diskVolumeSpace struct{ available, total int64 }

type hostDiskWarning int

const (
	hostDiskOK hostDiskWarning = iota
	hostDiskLow
	hostDiskCritical
)

type hostDiskWarningState struct{ low, critical bool }

// 5 GiB leaves room for Reclaim's 4 GiB reserve. Percentages warn earlier on
// large volumes; 1 GiB / 1% is the urgent tier. Recovery margins prevent
// repeated notices when another application hovers around a threshold.
func hostDiskThresholds(total int64) (low, critical, lowMargin, criticalMargin int64) {
	return max(5<<30, total/20), max(1<<30, total/100),
		max(1<<30, total/100), max(256<<20, total/400)
}

func (s *hostDiskWarningState) observe(space diskVolumeSpace) hostDiskWarning {
	if space.total <= 0 || space.available < 0 || space.available > space.total {
		return hostDiskOK
	}
	low, critical, lowMargin, criticalMargin := hostDiskThresholds(space.total)
	if space.available >= low+lowMargin {
		s.low = false
	}
	if space.available >= critical+criticalMargin {
		s.critical = false
	}
	if space.available < critical {
		// Going straight to critical should not later show a weaker notice
		// until the volume has recovered past the low warning's margin.
		s.low = true
		if !s.critical {
			s.critical = true
			return hostDiskCritical
		}
	} else if space.available < low && !s.low {
		s.low = true
		return hostDiskLow
	}
	return hostDiskOK
}

func boundedDiskBytes(bytes uint64) int64 {
	if bytes > uint64(1<<63-1) {
		return 1<<63 - 1
	}
	return int64(bytes)
}

type diskPauseKind int32

const (
	diskPauseNone diskPauseKind = iota
	// The Windows drive holding the guest's disk is full.
	diskPauseFull
	// A write to the guest's disk failed for another reason.
	diskPauseWriteError
)

// diskPauseEvent reads QEMU's report of a guest paused by a failed disk
// write. The guest's drive runs with werror=stop, so a failed write pauses
// the guest and is retried when it continues, instead of reaching Linux as
// an I/O error that corrupts or freezes its filesystem.
//
// QEMU's nospace flag would say whether the drive is full, but the Windows
// block backend reports a full drive as a plain write error, so the flag
// stays false there (block/file-win32.c returns EINVAL for a failed
// WriteFile without looking at ERROR_DISK_FULL). hostFull settles it from the
// free space Windows reports. Only a stop action means the guest is paused.
func diskPauseEvent(line string, hostFull func() bool) diskPauseKind {
	if !strings.Contains(line, "BLOCK_IO_ERROR") {
		return diskPauseNone
	}
	var event struct {
		Event string `json:"event"`
		Data  struct {
			Action  string `json:"action"`
			NoSpace bool   `json:"nospace"`
		} `json:"data"`
	}
	// A line that does not parse leaves the event empty.
	_ = json.Unmarshal([]byte(line), &event)
	if event.Event != "BLOCK_IO_ERROR" || event.Data.Action != "stop" {
		return diskPauseNone
	}
	if event.Data.NoSpace || hostFull != nil && hostFull() {
		return diskPauseFull
	}
	return diskPauseWriteError
}

// diskSpaceExhausted reports whether a failed write on this volume is
// explained by a full drive: less than the urgent warning tier is free.
func diskSpaceExhausted(space diskVolumeSpace) bool {
	if space.total <= 0 || space.available < 0 {
		return false
	}
	_, critical, _, _ := hostDiskThresholds(space.total)
	return space.available < critical
}

// diskSpaceStillBlocked is the fixed low floor below which Retry refuses to
// send `cont` immediately. Using a small fixed floor (64 MiB) rather than the
// 1% critical tier lets a user who freed a few GiB on a 1 TB drive resume
// cleanly instead of being locked out until 10+ GiB is free.
const diskPauseResumeFloorBytes = 64 << 20

func diskSpaceStillBlocked(space diskVolumeSpace) bool {
	if space.total <= 0 || space.available < 0 {
		return false
	}
	return space.available < diskPauseResumeFloorBytes
}
