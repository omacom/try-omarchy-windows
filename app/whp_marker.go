package main

import (
	"os"
	"path/filepath"
	"time"
)

// whp-requested records that Try Omarchy switched the Windows hypervisor on
// and Windows still has to restart. It only means something until the
// hypervisor is seen running: kept past that point, a hypervisor that is
// later switched off again would be blamed on the PC's firmware.
const whpRequestedFilename = "whp-requested"

type whpSetupStep int

const (
	// The hypervisor is running.
	whpReady whpSetupStep = iota
	// Offer to switch the Windows feature on.
	whpOfferEnable
	// The feature was switched on; Windows has not restarted since.
	whpRestartPending
	// Windows restarted after the feature was switched on and the
	// hypervisor still is not running: firmware virtualization is off.
	whpFirmwareDisabled
)

// whpNextStep decides what setup does about the hypervisor. hostDir holds the
// marker and bootTime is when Windows last started.
func whpNextStep(hostDir string, present bool, bootTime time.Time) whpSetupStep {
	marker := filepath.Join(hostDir, whpRequestedFilename)
	if present {
		// Confirmed working: the request is finished. If the hypervisor goes
		// away later, setup starts over and offers to enable it again.
		_ = os.Remove(marker)
		return whpReady
	}
	info, err := os.Stat(marker)
	if err != nil {
		return whpOfferEnable
	}
	if info.ModTime().Before(bootTime) {
		return whpFirmwareDisabled
	}
	return whpRestartPending
}
