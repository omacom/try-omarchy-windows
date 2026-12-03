package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWHPMarkerIsClearedOnceTheHypervisorRuns(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, whpRequestedFilename)
	boot := time.Now().Add(-time.Hour)
	write := func(age time.Duration) {
		t.Helper()
		if err := os.WriteFile(marker, []byte("requested\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		when := time.Now().Add(-age)
		if err := os.Chtimes(marker, when, when); err != nil {
			t.Fatal(err)
		}
	}

	if got := whpNextStep(dir, false, boot); got != whpOfferEnable {
		t.Fatalf("fresh PC: step %v, want the enable offer", got)
	}

	// Enabled a minute ago, Windows not restarted yet.
	write(time.Minute)
	if got := whpNextStep(dir, false, boot); got != whpRestartPending {
		t.Fatalf("before the restart: step %v, want restart pending", got)
	}

	// Enabled before the last restart and still not running: firmware.
	write(2 * time.Hour)
	if got := whpNextStep(dir, false, boot); got != whpFirmwareDisabled {
		t.Fatalf("after a restart without a hypervisor: step %v, want firmware advice", got)
	}

	// The hypervisor runs: setup is done and the marker must go.
	if got := whpNextStep(dir, true, boot); got != whpReady {
		t.Fatalf("hypervisor running: step %v", got)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("marker survived a confirmed hypervisor: %v", err)
	}

	// Months later the user turns the Windows feature off. That is not a
	// firmware problem: offer to enable it again.
	if got := whpNextStep(dir, false, time.Now().Add(-time.Minute)); got != whpOfferEnable {
		t.Fatalf("hypervisor switched off later: step %v, want the enable offer", got)
	}

	// With nothing to clear, a running hypervisor is simply ready.
	if got := whpNextStep(dir, true, boot); got != whpReady {
		t.Fatalf("hypervisor running without a marker: step %v", got)
	}
}
