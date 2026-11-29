//go:build windows

package main

import (
	"net"
	"time"
)

// connectionFromQEMU reports whether an accepted loopback connection belongs
// to this launcher's current QEMU. The guest bridges listen on fixed
// localhost ports that any local process, in any Windows session, can reach.
func connectionFromQEMU(conn net.Conn) bool {
	pid, err := loopbackPeerPID(conn)
	return err == nil && pid != 0 && pid == qemuPid.Load()
}

// acceptQEMUBridge serves this launcher's QEMU on a chardev bridge; see
// serveQEMUBridge for who gets in.
func acceptQEMUBridge(listener net.Listener, name string, serve func(net.Conn)) {
	serveQEMUBridge(listener, name, loopbackPeerPID, qemuPid.Load, serve)
}

func lifecycleConnectionFromQEMU(conn net.Conn) bool {
	peer, err := loopbackPeerPID(conn)
	return err == nil && lifecyclePIDFromQEMU(peer)
}

// lifecyclePIDFromQEMU checks an already looked-up peer, so the lifecycle
// listener applies its QEMU and same-user checks to one lookup.
func lifecyclePIDFromQEMU(peer uint32) bool {
	deadline := time.Now().Add(500 * time.Millisecond)
	return lifecyclePeerMatches(peer, qemuPid.Load, func() bool {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
		return true
	})
}
