package main

import (
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// bridgeFixture runs serveQEMUBridge on a loopback listener. The test decides
// which process each new connection appears to come from.
type bridgeFixture struct {
	t        *testing.T
	listener net.Listener
	nextPID  atomic.Uint32
	peerErr  atomic.Bool
	qemu     atomic.Uint32
	served   chan net.Conn
	release  chan struct{}
	done     chan struct{}
}

func newBridgeFixture(t *testing.T) *bridgeFixture {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &bridgeFixture{t: t, listener: listener, served: make(chan net.Conn, 8), release: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(f.done)
		serveQEMUBridge(listener, "test bridge",
			func(net.Conn) (uint32, error) {
				if f.peerErr.Load() {
					return f.nextPID.Load(), errors.New("owner lookup failed")
				}
				return f.nextPID.Load(), nil
			},
			f.qemu.Load,
			func(conn net.Conn) {
				f.served <- conn
				// Hold the bridge until the peer goes away, as a real bridge does.
				conn.Read(make([]byte, 1))
			})
	}()
	t.Cleanup(func() {
		listener.Close()
		<-f.done
	})
	return f
}

func (f *bridgeFixture) dial(pid uint32) net.Conn {
	f.t.Helper()
	f.nextPID.Store(pid)
	conn, err := net.Dial("tcp", f.listener.Addr().String())
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { conn.Close() })
	return conn
}

func (f *bridgeFixture) expectServed(what string) net.Conn {
	f.t.Helper()
	select {
	case conn := <-f.served:
		return conn
	case <-time.After(5 * time.Second):
		f.t.Fatalf("%s was not served", what)
		return nil
	}
}

func (f *bridgeFixture) expectRefused(conn net.Conn, what string) {
	f.t.Helper()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil || isTimeoutError(err) {
		f.t.Fatalf("%s was not closed by the bridge: %v", what, err)
	}
	select {
	case <-f.served:
		f.t.Fatalf("%s was served", what)
	default:
	}
}

func isTimeoutError(err error) bool {
	ne, ok := err.(net.Error)
	return ok && ne.Timeout()
}

func TestQEMUBridgeServesOnlyTheFirstConnectionOfItsQEMU(t *testing.T) {
	f := newBridgeFixture(t)
	f.qemu.Store(100)

	f.expectRefused(f.dial(7), "a connection from another process")

	chardev := f.dial(100)
	f.expectServed("QEMU's chardev")

	// A guest process connecting through QEMU's user network also carries
	// QEMU's PID. It must not get the camera, audio or Hello bridge.
	f.expectRefused(f.dial(100), "a second connection from QEMU's PID")

	// The chardev was not disturbed by the refused connection.
	chardev.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	if _, err := chardev.Read(make([]byte, 1)); !isTimeoutError(err) {
		t.Fatalf("the chardev connection was closed: %v", err)
	}

	// Once the chardev drops, QEMU's reconnect gets the bridge again.
	chardev.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.dial(100)
		select {
		case <-f.served:
			return
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatal("QEMU's reconnect was not served after the first connection closed")
		}
	}
}

// When the owner of a connection cannot be looked up, it is refused even if
// the lookup left behind a PID that happens to match.
func TestQEMUBridgeRefusesAPeerItCannotIdentify(t *testing.T) {
	f := newBridgeFixture(t)
	f.qemu.Store(100)
	f.peerErr.Store(true)
	f.expectRefused(f.dial(100), "a connection whose owner lookup failed")
	f.peerErr.Store(false)
	f.dial(100)
	f.expectServed("QEMU's chardev after the failed lookup")
}

// No QEMU is running between a guest reboot's two processes. Nothing may be
// served then, not even a peer whose PID could not be read (0).
func TestQEMUBridgeServesNobodyWhileNoQEMURuns(t *testing.T) {
	f := newBridgeFixture(t)
	f.qemu.Store(0)
	f.expectRefused(f.dial(0), "a connection while no QEMU runs")
	f.expectRefused(f.dial(100), "a stale QEMU PID while no QEMU runs")
}

func TestQEMUBridgeHandsOverToARestartedQEMU(t *testing.T) {
	f := newBridgeFixture(t)
	f.qemu.Store(100)
	old := f.dial(100)
	f.expectServed("the first QEMU")

	// A guest reboot starts a new QEMU. Its chardev must not wait for the old
	// connection to notice that its process is gone.
	f.qemu.Store(200)
	f.dial(200)
	f.expectServed("the restarted QEMU")
	old.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := old.Read(make([]byte, 1)); err == nil || isTimeoutError(err) {
		t.Fatalf("the previous QEMU's connection stayed open: %v", err)
	}
	f.expectRefused(f.dial(100), "the previous QEMU's PID")
}

func TestQEMUBridgeGateReleaseIgnoresAReplacedHolder(t *testing.T) {
	var gate qemuBridgeGate
	first, firstPeer := net.Pipe()
	second, secondPeer := net.Pipe()
	defer firstPeer.Close()
	defer secondPeer.Close()
	if ok, _ := gate.admit(first, 100, 100); !ok {
		t.Fatal("first connection refused")
	}
	ok, stale := gate.admit(second, 200, 200)
	if !ok || stale != first {
		t.Fatalf("restarted QEMU: admitted=%v stale=%v", ok, stale)
	}
	// The old connection's serve loop ends later. It must not free the slot
	// that now belongs to the new QEMU.
	gate.release(first)
	third, thirdPeer := net.Pipe()
	defer thirdPeer.Close()
	if ok, _ := gate.admit(third, 200, 200); ok {
		t.Fatal("a second connection was admitted after the stale holder released")
	}
	gate.release(second)
	if ok, _ := gate.admit(third, 200, 200); !ok {
		t.Fatal("the bridge stayed taken after its holder released")
	}
	if ok, _ := gate.admit(first, 0, 0); ok {
		t.Fatal("a connection was admitted while no QEMU runs")
	}
}

func TestQEMUBridgesAvoidTheAddressGuestsCanReach(t *testing.T) {
	ip := net.ParseIP(qemuBridgeHost)
	if ip == nil || !ip.IsLoopback() {
		t.Fatalf("bridge host %q is not a loopback address", qemuBridgeHost)
	}
	// QEMU's user network connects guests to 127.0.0.1 for 10.0.2.2.
	if ip.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Fatal("bridges listen where QEMU's user network delivers guest connections")
	}
}
