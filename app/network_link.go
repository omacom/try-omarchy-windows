package main

import (
	"context"
	"errors"
	"sync/atomic"
	"time"
)

// Disconnecting Omarchy's network from the tray. QEMU takes the link of the
// guest's network card down, which the guest sees as an unplugged cable.
//
// The clipboard, file drops and the guest agent reach the launcher over that
// same card, at 10.0.2.2, so they pause with it. The shared folder, camera,
// sound and Windows Hello have devices of their own and carry on.

// networkOffGeneration is the QEMU run whose network is disconnected, or 0.
// Every QEMU starts connected: the guest confirms an update by reporting over
// the network that it is up. Naming the run keeps a reboot inside Omarchy from
// leaving the tray saying the network is off.
var networkOffGeneration atomic.Uint64

func guestNetworkOff() bool {
	off := networkOffGeneration.Load()
	return off != 0 && off == guestRuntimeGeneration.Load()
}

// networkHangupDelay gives QEMU time to pass the closed connections on to the
// guest before the link goes down.
const networkHangupDelay = 200 * time.Millisecond

// setGuestNetwork connects or disconnects the running guest's network. hangUp
// closes the launcher's own connections from the guest. It runs before the
// link goes down because the guest only waits for Windows on some of them: it
// would never notice that QEMU had given up on one in the meantime, and the
// Windows clipboard would stay disconnected after the network is back.
func setGuestNetwork(ctx context.Context, connected bool, hangUp func()) error {
	generation := guestRuntimeGeneration.Load()
	client, err := dialQMPControl(ctx, qmpToolsPort)
	if err != nil {
		return err
	}
	defer client.Close()
	if !connected {
		networkOffGeneration.Store(generation)
		guestCompositorHealth.network(false)
		hangUp()
		time.Sleep(networkHangupDelay)
	}
	// Taking the netdev's link down takes the card's down with it.
	err = client.Call(ctx, "set_link", map[string]any{"name": "n0", "up": connected}, nil)
	// Without an answer the link may be down all the same. Leaving the network
	// marked off then keeps Reconnect network in the tray, which is safe to
	// choose either way.
	var refused *qmpCommandError
	backOn := connected && err == nil
	neverOff := !connected && errors.As(err, &refused)
	if backOn || neverOff {
		networkOffGeneration.Store(0)
		guestCompositorHealth.network(true)
	}
	return err
}
