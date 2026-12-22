package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

type networkReply int

const (
	replyDone networkReply = iota
	replyRefused
	replyLost // the command arrives, but the connection closes without an answer
)

// fakeNetworkQEMU answers on the tools control socket and records the commands
// it was sent after the handshake.
func fakeNetworkQEMU(t *testing.T, record func(string), reply networkReply) {
	t.Helper()
	dir, err := os.MkdirTemp(os.TempDir(), "tom-net-")
	if err != nil {
		t.Fatal(err)
	}
	previous := qmpControlDirectory
	qmpControlDirectory = func() (string, error) { return dir, nil }
	path, err := qmpControlPath(qmpToolsPort)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		listener.Close()
		qmpControlDirectory = previous
		os.RemoveAll(dir)
	})
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				fmt.Fprintln(conn, `{"QMP":{"version":{"qemu":{"major":11}},"capabilities":[]}}`)
				lines := bufio.NewScanner(conn)
				for lines.Scan() {
					var request struct {
						Execute   string          `json:"execute"`
						Arguments json.RawMessage `json:"arguments"`
						ID        string          `json:"id"`
					}
					if json.Unmarshal(lines.Bytes(), &request) != nil {
						return
					}
					if request.Execute != "qmp_capabilities" {
						record(request.Execute + " " + string(request.Arguments))
						if reply == replyLost {
							return
						}
						if reply == replyRefused {
							fmt.Fprintf(conn, "{\"error\":{\"class\":\"GenericError\",\"desc\":\"refused\"},\"id\":%q}\n", request.ID)
							continue
						}
					}
					fmt.Fprintf(conn, "{\"return\":{},\"id\":%q}\n", request.ID)
				}
			}()
		}
	}()
}

// runningGuest pretends QEMU run number generation is up, and puts the shared
// state back afterwards.
func runningGuest(t *testing.T, generation uint64) {
	t.Helper()
	previous := guestRuntimeGeneration.Load()
	t.Cleanup(func() {
		guestRuntimeGeneration.Store(previous)
		networkOffGeneration.Store(0)
		guestCompositorHealth.boot(time.Now())
	})
	guestRuntimeGeneration.Store(generation)
	guestCompositorHealth.boot(time.Now())
}

func TestNetworkDisconnectHangsUpBeforeTheLinkGoesDown(t *testing.T) {
	runningGuest(t, 7)
	steps := make(chan string, 8)
	fakeNetworkQEMU(t, func(command string) { steps <- command }, replyDone)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	hangUp := func() {
		// The guest's agent goes away now, and must not be taken for a
		// guest that is shutting down.
		if !guestNetworkOff() {
			t.Error("the connections closed before the network was marked off")
		}
		steps <- "hang up"
	}
	if err := setGuestNetwork(ctx, false, hangUp); err != nil {
		t.Fatal(err)
	}
	if !guestNetworkOff() {
		t.Fatal("the network is not marked off")
	}
	if err := setGuestNetwork(ctx, true, hangUp); err != nil {
		t.Fatal(err)
	}
	if guestNetworkOff() {
		t.Fatal("the network is still marked off")
	}
	close(steps)
	var got []string
	for step := range steps {
		got = append(got, step)
	}
	want := []string{"hang up", `set_link {"name":"n0","up":false}`, `set_link {"name":"n0","up":true}`}
	if !slices.Equal(got, want) {
		t.Fatalf("steps = %q, want %q", got, want)
	}
}

func TestNetworkIsBackAfterAGuestReboot(t *testing.T) {
	runningGuest(t, 7)
	fakeNetworkQEMU(t, func(string) {}, replyDone)
	if err := setGuestNetwork(context.Background(), false, func() {}); err != nil {
		t.Fatal(err)
	}
	// The supervisor starts a new QEMU, whose network is connected.
	guestRuntimeGeneration.Add(1)
	if guestNetworkOff() {
		t.Fatal("a new QEMU inherited the disconnected network")
	}
}

func TestNetworkStateFollowsARefusedCommand(t *testing.T) {
	runningGuest(t, 7)
	fakeNetworkQEMU(t, func(string) {}, replyRefused)
	if err := setGuestNetwork(context.Background(), false, func() {}); err == nil {
		t.Fatal("a refused disconnect was reported as done")
	}
	if guestNetworkOff() || guestCompositorHealth.offline {
		t.Fatal("a refused disconnect left the network marked off")
	}
	networkOffGeneration.Store(7)
	guestCompositorHealth.network(false)
	if err := setGuestNetwork(context.Background(), true, func() {}); err == nil {
		t.Fatal("a refused reconnect was reported as done")
	}
	if !guestNetworkOff() || !guestCompositorHealth.offline {
		t.Fatal("a refused reconnect marked the network as back")
	}
}

func TestNetworkStaysReconnectableWhenTheReplyIsLost(t *testing.T) {
	runningGuest(t, 7)
	fakeNetworkQEMU(t, func(string) {}, replyLost)
	for _, connect := range []bool{false, true} {
		if err := setGuestNetwork(context.Background(), connect, func() {}); err == nil {
			t.Fatalf("connect=%v: a lost reply was reported as done", connect)
		}
		if !guestNetworkOff() || !guestCompositorHealth.offline {
			t.Fatalf("connect=%v: a lost reply left no way to reconnect", connect)
		}
	}
}

func TestNetworkIsLeftAloneWithoutQEMU(t *testing.T) {
	runningGuest(t, 7)
	previous := qmpControlDirectory
	dir := t.TempDir()
	qmpControlDirectory = func() (string, error) { return dir, nil }
	defer func() { qmpControlDirectory = previous }()
	err := setGuestNetwork(context.Background(), false, func() { t.Error("closed the guest's connections") })
	if err == nil || guestNetworkOff() {
		t.Fatalf("err = %v, off = %v", err, guestNetworkOff())
	}
}

// set_link names the netdev. Its card must be the guest's only one, or taking
// it down would leave another way out.
func TestGuestHasOneNetworkCardOnTheSwitchedNetdev(t *testing.T) {
	cfg := &config{qmpDir: "controls", memMiB: 2048, cpus: 2, guestDir: "guest", vmDir: "vm", disk: "disk.raw", diskFormat: "raw", audio: "none"}
	var cards, netdevs []string
	args := buildQemuArgs(cfg, "root=/dev/vda")
	for i, arg := range args {
		switch {
		case arg == "-netdev":
			netdevs = append(netdevs, args[i+1])
		case arg == "-device" && strings.Contains(args[i+1], "netdev="):
			cards = append(cards, args[i+1])
		}
	}
	if len(cards) != 1 || !strings.Contains(cards[0], "netdev=n0") {
		t.Fatalf("network cards = %q", cards)
	}
	if len(netdevs) != 1 || !strings.HasPrefix(netdevs[0], "user,id=n0") {
		t.Fatalf("netdevs = %q", netdevs)
	}
}

func TestWindowKeepsFollowingWhileTheNetworkIsOff(t *testing.T) {
	runningGuest(t, 7)
	previous := guestFollowsWindow.Load()
	defer guestFollowsWindow.Store(previous)
	guestFollowsWindow.Store(true)
	networkOffGeneration.Store(7)
	guestAgentDisconnected()
	if !guestFollowsWindow.Load() {
		t.Fatal("losing the agent with the network off was taken for a shutdown")
	}
	networkOffGeneration.Store(0)
	guestAgentDisconnected()
	if guestFollowsWindow.Load() {
		t.Fatal("losing the agent with the network on was not taken for a shutdown")
	}
}

// The guest only waits for data on both of these connections, so it learns
// that they are gone from the close alone.
func TestHangingUpReachesTheGuest(t *testing.T) {
	closed := func(name string, guest net.Conn) {
		t.Helper()
		guest.SetReadDeadline(time.Now().Add(2 * time.Second))
		if _, err := io.Copy(io.Discard, guest); err != nil {
			t.Fatalf("%s: the guest's connection stayed open: %v", name, err)
		}
	}
	host, guest := net.Pipe()
	defer guest.Close()
	a := &guestAgent{now: time.Now}
	served := make(chan struct{})
	go func() { a.serve(host); close(served) }()
	fmt.Fprintln(guest, "hello 7")
	if _, err := bufio.NewReader(guest).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	a.hangUp()
	closed("agent", guest)
	<-served
	if a.sendTime("test") {
		t.Fatal("the agent still counts as connected")
	}
	a.hangUp() // nothing connected

	host, guest = net.Pipe()
	defer guest.Close()
	b := &clipBridge{pullConn: host, transferEnabled: true, lastSequenceKnown: true}
	b.hangUp()
	closed("clipboard", guest)
	if err := b.offerDroppedFiles(droppedFiles{paths: []string{"file"}}); err == nil {
		t.Fatal("a file drop was accepted without a guest to send it to")
	}
	b.hangUp() // nothing connected
}
