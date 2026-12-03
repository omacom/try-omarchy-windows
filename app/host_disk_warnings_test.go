package main

import (
	"math"
	"path/filepath"
	"testing"
)

func TestHostDiskWarningThresholds(t *testing.T) {
	for _, tc := range []struct {
		name                                            string
		total, low, critical, lowMargin, criticalMargin int64
	}{
		{"small drive", 40 << 30, 5 << 30, 1 << 30, 1 << 30, 256 << 20},
		{"100 GiB drive", 100 << 30, 5 << 30, 1 << 30, 1 << 30, 256 << 20},
		{"large drive", 1000 << 30, 50 << 30, 10 << 30, 10 << 30, 2560 << 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			low, critical, lowMargin, criticalMargin := hostDiskThresholds(tc.total)
			if low != tc.low || critical != tc.critical || lowMargin != tc.lowMargin || criticalMargin != tc.criticalMargin {
				t.Fatalf("thresholds=%d %d margins=%d %d", low, critical, lowMargin, criticalMargin)
			}
			for _, step := range []struct {
				available int64
				want      hostDiskWarning
			}{
				{low, hostDiskOK}, {low - 1, hostDiskLow}, {critical, hostDiskLow}, {critical - 1, hostDiskCritical}, {0, hostDiskCritical},
			} {
				var state hostDiskWarningState
				if got := state.observe(diskVolumeSpace{step.available, tc.total}); got != step.want {
					t.Fatalf("available=%d: got %v want %v", step.available, got, step.want)
				}
			}
		})
	}
}

func TestHostDiskWarningsOncePerCrossingWithHysteresis(t *testing.T) {
	for _, total := range []int64{40 << 30, 1000 << 30} {
		low, critical, lowMargin, criticalMargin := hostDiskThresholds(total)
		var state hostDiskWarningState
		for i, step := range []struct {
			available int64
			want      hostDiskWarning
		}{
			{low, hostDiskOK}, {low - 1, hostDiskLow}, {low - 1, hostDiskOK},
			{low + lowMargin - 1, hostDiskOK}, {low - 1, hostDiskOK},
			{critical - 1, hostDiskCritical}, {0, hostDiskOK},
			{critical + criticalMargin - 1, hostDiskOK}, {critical - 1, hostDiskOK},
			{critical + criticalMargin, hostDiskOK}, {critical - 1, hostDiskCritical},
			{low + lowMargin, hostDiskOK}, {low - 1, hostDiskLow},
			{low + lowMargin, hostDiskOK}, {0, hostDiskCritical},
			{critical + criticalMargin, hostDiskOK}, {low - 1, hostDiskOK},
		} {
			if got := state.observe(diskVolumeSpace{step.available, total}); got != step.want {
				t.Fatalf("total=%d step=%d available=%d: got %v want %v", total, i, step.available, got, step.want)
			}
		}
	}
}

func TestHostDiskWarningInvalidSamplesPreserveState(t *testing.T) {
	state := hostDiskWarningState{low: true, critical: true}
	for _, space := range []diskVolumeSpace{{-1, 40 << 30}, {1, 0}, {1, -1}, {41 << 30, 40 << 30}} {
		if got := state.observe(space); got != hostDiskOK || state != (hostDiskWarningState{true, true}) {
			t.Fatalf("invalid sample changed warning state: %v %v", got, state)
		}
	}
	low, critical, lowMargin, criticalMargin := hostDiskThresholds(math.MaxInt64)
	if low+lowMargin <= 0 || critical+criticalMargin <= 0 || boundedDiskBytes(math.MaxUint64) != math.MaxInt64 {
		t.Fatal("large volume overflow")
	}
}

func TestHostDiskVolumeSpaceUsesDataDirectory(t *testing.T) {
	dir := t.TempDir()
	space, err := platformDiskVolumeSpace(filepath.Join(dir, "not-yet-created", "vm"))
	if err != nil || space.available < 0 || space.total <= 0 || space.available > space.total {
		t.Fatalf("volume space=%v err=%v", space, err)
	}
	free, err := platformDiskFreeBytes(dir)
	if err != nil || free < 0 || free > space.total {
		t.Fatalf("existing preflight free bytes=%d err=%v", free, err)
	}
}

func TestDiskPauseEvent(t *testing.T) {
	const fullWindows = `{"event":"BLOCK_IO_ERROR","data":{"device":"virtio0","operation":"write","action":"stop","nospace":false,"reason":"Invalid argument"}}`
	for _, tc := range []struct {
		line     string
		hostFull bool
		want     diskPauseKind
	}{
		// QEMU's own flag, as other hosts and a fixed runtime report it.
		{`{"event":"BLOCK_IO_ERROR","data":{"action":"stop","nospace":true,"operation":"write"}}`, false, diskPauseFull},
		// What the Windows runtime reports for a full drive: no flag, so the
		// free space decides.
		{fullWindows, true, diskPauseFull},
		{fullWindows, false, diskPauseWriteError},
		{`{"event":"BLOCK_IO_ERROR","data":{"action":"stop","reason":"No space left on device"}}`, false, diskPauseWriteError},
		// Not paused: the guest got the error, or nothing happened.
		{`{"event":"BLOCK_IO_ERROR","data":{"action":"report","nospace":true}}`, true, diskPauseNone},
		{`{"event":"BLOCK_IO_ERROR","data":{"action":"ignore","nospace":true}}`, true, diskPauseNone},
		{`{"event":"STOP","data":{"action":"stop","nospace":true}}`, true, diskPauseNone},
		// A guest paused before QMP connected shows up on query-status.
		{`{"return":{"status":"io-error"}}`, true, diskPauseFull},
		{`{"return":{"running":false,"status":"io-error"}}`, false, diskPauseWriteError},
		{`{"return":{"running":false,"status":"paused"}}`, true, diskPauseNone},
		{`{"return":{"running":true,"status":"running"}}`, true, diskPauseNone},
		{`{"return":{"status":"io-error"`, true, diskPauseNone},
		{`{"event":"BLOCK_IO_ERROR"`, true, diskPauseNone},
		{`{"event":"BLOCK_IO_ERROR","data":{"action":"stop","nospace":true}`, true, diskPauseNone},
		// Another event that merely mentions the name.
		{`{"event":"JOB_STATUS_CHANGE","data":{"action":"stop","id":"BLOCK_IO_ERROR","nospace":true}}`, true, diskPauseNone},
		{`{"event":"JOB_STATUS_CHANGE","data":{"status":"io-error"}}`, true, diskPauseNone},
		{`{"data":"io-error"}`, true, diskPauseNone},
	} {
		asked := false
		got := diskPauseEvent(tc.line, func() bool { asked = true; return tc.hostFull })
		if got != tc.want {
			t.Errorf("%s (host full %v): got %v want %v", tc.line, tc.hostFull, got, tc.want)
		}
		if tc.want == diskPauseNone && asked {
			t.Errorf("%s: queried the drive for a line that is not a pause", tc.line)
		}
	}
	if got := diskPauseEvent(fullWindows, nil); got != diskPauseWriteError {
		t.Errorf("without a free-space check: got %v", got)
	}
	if got := diskPauseEvent(`{"return":{"status":"io-error"}}`, nil); got != diskPauseWriteError {
		t.Errorf("io-error without a free-space check: got %v", got)
	}
}

func TestDiskPauseTrackerReportsQueryStatusOnceUntilResume(t *testing.T) {
	var tracker diskPauseTracker
	queries := 0
	hostFull := func() bool { queries++; return true }

	const ioErrorReply = `{"return":{"running":false,"status":"io-error"}}`
	const blockEvent = `{"event":"BLOCK_IO_ERROR","data":{"action":"stop","nospace":true}}`

	// First io-error status reply reports the pause.
	paused, resumed := tracker.observe(ioErrorReply, hostFull)
	if paused != diskPauseFull || resumed || queries != 1 {
		t.Fatalf("first io-error: paused=%v resumed=%t queries=%d", paused, resumed, queries)
	}
	// Repeated polls, late events, and unrelated events mentioning RESUME
	// must not report again, clear the pause, or re-query space.
	for _, line := range []string{
		ioErrorReply,
		blockEvent,
		`{"return":{"running":false,"status":"io-error"}}`,
		`{"event":"JOB_STATUS_CHANGE","data":{"id":"RESUME"}}`,
	} {
		paused, resumed = tracker.observe(line, hostFull)
		if paused != diskPauseNone || resumed || queries != 1 {
			t.Fatalf("repeat %s: paused=%v resumed=%t queries=%d", line, paused, resumed, queries)
		}
	}
	// RESUME clears the pause so a later failure reports again.
	paused, resumed = tracker.observe(`{"event":"RESUME"}`, hostFull)
	if paused != diskPauseNone || !resumed {
		t.Fatalf("resume: paused=%v resumed=%t", paused, resumed)
	}
	// A duplicate RESUME does not clear again.
	paused, resumed = tracker.observe(`{"event":"RESUME"}`, hostFull)
	if paused != diskPauseNone || resumed {
		t.Fatalf("duplicate resume: paused=%v resumed=%t", paused, resumed)
	}
	// A new io-error after resume reports once more.
	paused, resumed = tracker.observe(ioErrorReply, func() bool { return false })
	if paused != diskPauseWriteError || resumed {
		t.Fatalf("second pause: paused=%v resumed=%t", paused, resumed)
	}
}

func TestDiskSpaceExhausted(t *testing.T) {
	const gib = int64(1) << 30
	for _, tc := range []struct {
		space diskVolumeSpace
		want  bool
	}{
		{diskVolumeSpace{available: 0, total: 256 * gib}, true},
		{diskVolumeSpace{available: 200 << 20, total: 256 * gib}, true},
		// Below 1% of a large drive is still out of room for a growing disk.
		{diskVolumeSpace{available: 15 * gib, total: 2000 * gib}, true},
		{diskVolumeSpace{available: 3 * gib, total: 256 * gib}, false},
		{diskVolumeSpace{available: 100 * gib, total: 256 * gib}, false},
		{diskVolumeSpace{}, false},
		{diskVolumeSpace{available: -1, total: 256 * gib}, false},
	} {
		if got := diskSpaceExhausted(tc.space); got != tc.want {
			t.Errorf("%+v: got %v want %v", tc.space, got, tc.want)
		}
	}
}

func TestDiskSpaceStillBlocked(t *testing.T) {
	const gib = int64(1) << 30
	for _, tc := range []struct {
		space diskVolumeSpace
		want  bool
	}{
		{diskVolumeSpace{available: 0, total: 1000 * gib}, true},
		{diskVolumeSpace{available: 32 << 20, total: 1000 * gib}, true},
		// Freeing a few GiB on a 1 TB drive must allow Retry to resume.
		{diskVolumeSpace{available: 3 * gib, total: 1000 * gib}, false},
		{diskVolumeSpace{available: 64 << 20, total: 256 * gib}, false},
		{diskVolumeSpace{}, false},
		{diskVolumeSpace{available: -1, total: 256 * gib}, false},
	} {
		if got := diskSpaceStillBlocked(tc.space); got != tc.want {
			t.Errorf("%+v: got %v want %v", tc.space, got, tc.want)
		}
	}
}
