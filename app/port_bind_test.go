package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
)

func TestClassifyPortBind(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, err = net.Listen("tcp", listener.Addr().String())
	if err == nil {
		t.Fatal("a second listener bound the same port")
	}
	if got := classifyPortBind(err); got != portBindInUse {
		t.Fatalf("a port with a listener classified as %v (%v)", got, err)
	}
	// net.Listen reports a reserved port as an *net.OpError wrapping the
	// socket error; build the same shape.
	denied := &net.OpError{Op: "listen", Net: "tcp", Err: os.NewSyscallError("bind", errPortDenied)}
	if got := classifyPortBind(denied); got != portBindReserved {
		t.Fatalf("a refused port classified as %v", got)
	}
	if got := classifyPortBind(errors.New("anything else")); got != portBindOther {
		t.Fatalf("an unrelated error classified as %v", got)
	}
}

// A port Windows has reserved, or one another program holds, is not a second
// copy of Try Omarchy, and the message must not say so.
func TestPortBindMessagesNeverClaimTryOmarchyIsRunning(t *testing.T) {
	inUse := &net.OpError{Op: "listen", Net: "tcp", Err: os.NewSyscallError("bind", errPortInUse)}
	denied := &net.OpError{Op: "listen", Net: "tcp", Err: os.NewSyscallError("bind", errPortDenied)}
	other := errors.New("no buffer space")
	seen := map[string]bool{}
	for _, err := range []error{inUse, denied, other} {
		message := portBindMessage(4448, err)
		if !strings.Contains(message, "4448") {
			t.Fatalf("message does not name the port: %q", message)
		}
		if strings.Contains(strings.ToLower(message), "already running") {
			t.Fatalf("message claims a running copy: %q", message)
		}
		seen[message] = true
		reason := optionalPortReason(4453, err)
		if !strings.Contains(reason, "4453") {
			t.Fatalf("reason does not name the port: %q", reason)
		}
		seen[reason] = true
	}
	if len(seen) != 6 {
		t.Fatalf("the three causes are not told apart: %v", fmt.Sprint(seen))
	}
	if !strings.Contains(portBindMessage(4448, other), other.Error()) {
		t.Fatal("an unexplained failure lost its detail")
	}
}
