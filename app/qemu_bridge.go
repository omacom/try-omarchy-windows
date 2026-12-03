package main

import (
	"fmt"
	"net"
	"sync"
)

// qemuBridgeHost is where the camera, audio and Windows Hello bridges listen
// and where QEMU's chardevs are told to connect.
//
// It is deliberately not 127.0.0.1. QEMU's user network turns a guest
// connection to 10.0.2.2 into a connection to 127.0.0.1 made by the QEMU
// process itself, so a listener there is reachable by every guest process
// and the peer still looks like QEMU. Only 10.0.2.2 (to 127.0.0.1) and
// explicit hostfwd rules are mapped, so an unprivileged guest process
// reaches its own loopback at 127.0.0.2 instead of the host. Libslirp does
// not filter guest packets sent directly to 127.0.0.2, so guest root could
// still make QEMU connect there; the control that stops a guest connection
// from taking a bridge is qemuBridgeGate, which serves only the first
// connection from the current QEMU's PID (its chardev, connected before the
// guest boots).
const qemuBridgeHost = "127.0.0.2"

func qemuBridgeAddress(port int) string {
	return net.JoinHostPort(qemuBridgeHost, fmt.Sprint(port))
}

func qemuBridgeChardev(id string, port int) string {
	return fmt.Sprintf("socket,id=%s,host=%s,port=%d,reconnect-ms=1000", id, qemuBridgeHost, port)
}

// qemuBridgeGate gives a bridge to one connection per QEMU process. QEMU
// connects its chardev before the guest runs, so the first connection from a
// QEMU is the chardev and holds the bridge. A second connection carrying the
// same PID is not the chardev and is refused instead of sharing the camera,
// audio controls or Windows Hello.
type qemuBridgeGate struct {
	mu        sync.Mutex
	holder    net.Conn
	holderPID uint32
}

// admit reports whether conn, owned by pid, may use the bridge while qemu is
// the launcher's QEMU. stale is a holder left over from an earlier QEMU; the
// caller closes it.
func (g *qemuBridgeGate) admit(conn net.Conn, pid, qemu uint32) (admitted bool, stale net.Conn) {
	if pid == 0 || pid != qemu {
		return false, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.holder != nil {
		if g.holderPID == qemu {
			return false, nil
		}
		stale = g.holder
	}
	g.holder, g.holderPID = conn, pid
	return true, stale
}

func (g *qemuBridgeGate) release(conn net.Conn) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.holder == conn {
		g.holder, g.holderPID = nil, 0
	}
}

// serveQEMUBridge serves the launcher's QEMU, one connection at a time, until
// the listener closes. Everything else is closed at once. QEMU's chardevs
// reconnect every second, so a connection refused before the supervisor
// records the new PID, or while an old connection is still closing, is
// simply retried.
func serveQEMUBridge(listener net.Listener, name string, peerPID func(net.Conn) (uint32, error), qemu func() uint32, serve func(net.Conn)) {
	var gate qemuBridgeGate
	for {
		conn, err := listener.Accept()
		if err != nil {
			logf("%s: accept: %v", name, err)
			return
		}
		pid, err := peerPID(conn)
		if err != nil {
			// An owner that cannot be established is nobody's QEMU.
			pid = 0
		}
		admitted, stale := gate.admit(conn, pid, qemu())
		if !admitted {
			logf("%s: refused a connection that is not the chardev of Omarchy's QEMU (peer PID %d)", name, pid)
			conn.Close()
			continue
		}
		if stale != nil {
			stale.Close()
		}
		go func() {
			defer gate.release(conn)
			defer conn.Close()
			serve(conn)
		}()
	}
}
