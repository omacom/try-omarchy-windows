//go:build windows

package main

import (
	"context"
	"sync/atomic"
	"time"
)

var networkSwitching atomic.Bool

// guestNetworkSwitchable reports whether the tray can connect or disconnect
// the network now. Early in a boot QEMU's monitor must be left alone, and the
// guest still has to report over the network that it is up.
func guestNetworkSwitchable() bool {
	return guestUp.Load() && bootAnnouncedReady.Load() && !networkSwitching.Load()
}

// switchGuestNetwork runs off the tray's message loop, which also handles
// Windows going to sleep.
func switchGuestNetwork(connect bool) {
	if !guestNetworkSwitchable() || !networkSwitching.CompareAndSwap(false, true) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	err := setGuestNetwork(ctx, connect, hangUpGuestConnections)
	cancel()
	networkSwitching.Store(false)
	switch {
	case err != nil && connect:
		logf("network: could not reconnect: %v", err)
		errorBox(uiTextWith("tray.network.connect_failed", map[string]string{"error": err.Error()}))
	case err != nil && guestNetworkOff():
		logf("network: disconnecting was not confirmed: %v", err)
		errorBox(uiTextWith("tray.network.disconnect_unconfirmed", map[string]string{"error": err.Error()}))
	case err != nil:
		logf("network: could not disconnect: %v", err)
		errorBox(uiTextWith("tray.network.disconnect_failed", map[string]string{"error": err.Error()}))
	case connect:
		logf("network: reconnected from the tray")
	default:
		logf("network: disconnected from the tray")
		showTrayNotice(uiText("tray.network.off_title"), uiText("tray.network.off"))
	}
}

func hangUpGuestConnections() {
	if a := theAgent.Load(); a != nil {
		a.hangUp()
	}
	if b := desktopClipboard.Load(); b != nil {
		b.hangUp()
	}
}
