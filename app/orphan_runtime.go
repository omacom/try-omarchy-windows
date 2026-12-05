package main

import (
	"bufio"
	"os"
	"path/filepath"
	"time"
)

// A launcher that dies (a crash, Task Manager, an antivirus kill) leaves its
// QEMU running: the guest is still writing to the disk and the runtime's
// files are in use. A new launcher must settle that before it recovers
// updates, publishes payloads or prepares the disk, or it works on files a
// live VM owns and then stops with an error that names no way out.

type orphanState int

const (
	orphanRunning  orphanState = iota
	orphanGuestOff             // the guest powered off but QEMU has not exited
	orphanGone
)

const (
	orphanShutdownGrace = 90 * time.Second
	orphanForceGrace    = 20 * time.Second
	orphanPollInterval  = 500 * time.Millisecond
)

// orphanRuntime is how the launcher reaches a QEMU it did not start.
type orphanRuntime struct {
	cleanExit    func() bool        // this runtime confirmed a clean guest exit
	alive        func() bool        // a runtime answers on the private control sockets
	confirm      func() bool        // may Omarchy be shut down now?
	powerdown    func() error       // ask the guest to shut down
	state        func() orphanState // where the shutdown has got to
	quit         func() error       // stop QEMU without waiting for the guest
	confirmForce func() bool        // the guest did not shut down: stop it anyway?
	failed       func()             // QEMU could not be stopped
	now          func() time.Time
	sleep        func(time.Duration)
}

// QEMU records a clean exit after closing its disks. Match the run ID so a
// leftover log cannot hide an interrupted session.
func runtimeReportedCleanExit(vmDir string) bool {
	record, err := readGuestExit(filepath.Dir(vmDir))
	if err != nil || record.RunID == "" {
		return false
	}
	log, err := os.Open(filepath.Join(vmDir, "qemu-stderr.log"))
	if err != nil {
		return false
	}
	defer log.Close()
	marker := "Try Omarchy: guest shutdown completed " + record.RunID
	lines := bufio.NewReader(log)
	oversized := false
	for {
		line, prefix, err := lines.ReadLine()
		if err != nil {
			return false
		}
		if !oversized && !prefix && string(line) == marker {
			return true
		}
		oversized = prefix
	}
}

// resolve settles a leftover runtime. proceed is false when the launch must
// stop without touching anything. clean reports that the guest shut down by
// itself, so the session it belonged to did not end uncleanly after all.
func (o orphanRuntime) resolve() (proceed, clean bool) {
	if !o.alive() {
		return true, o.cleanExit()
	}
	confirmed := o.confirm()
	if !o.alive() {
		return true, o.cleanExit()
	}
	if !confirmed {
		return false, false
	}
	now := o.now
	if now == nil {
		now = time.Now
	}
	deadline := now().Add(orphanShutdownGrace)
	_ = o.powerdown()
	forced := false
	for {
		switch o.state() {
		case orphanGone:
			return true, o.cleanExit()
		case orphanGuestOff:
			// The guest is down; only the QEMU process is left to reap.
			_ = o.quit()
		}
		if !now().Before(deadline) {
			if forced {
				o.failed()
				return false, false
			}
			confirmed := o.confirmForce()
			if !o.alive() {
				return true, o.cleanExit()
			}
			if !confirmed {
				return false, false
			}
			forced = true
			deadline = now().Add(orphanForceGrace)
			_ = o.quit()
		}
		o.sleep(orphanPollInterval)
	}
}
