package main

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

type fakeClipboardFormats struct {
	present    map[string]bool
	flags      map[string]uint32
	unreadable bool
}

func (f fakeClipboardFormats) available(name string) bool { return f.present[name] }
func (f fakeClipboardFormats) flag(name string) (uint32, bool) {
	if f.unreadable {
		return 0, false
	}
	return f.flags[name], true
}

func TestClipboardHostPrivacy(t *testing.T) {
	for name, test := range map[string]struct {
		formats fakeClipboardFormats
		want    clipboardReadStatus
	}{
		"an ordinary copy is shared": {
			fakeClipboardFormats{}, clipboardReady,
		},
		"a password manager's exclusion is honored": {
			fakeClipboardFormats{present: map[string]bool{clipboardFormatExcludeMonitors: true}}, clipboardRejected,
		},
		"the older viewer-ignore marker is honored": {
			fakeClipboardFormats{present: map[string]bool{clipboardFormatViewerIgnore: true}}, clipboardRejected,
		},
		"a copy kept out of clipboard history stays on Windows": {
			fakeClipboardFormats{present: map[string]bool{clipboardFormatHistory: true}, flags: map[string]uint32{clipboardFormatHistory: 0}}, clipboardRejected,
		},
		"a copy kept off other devices stays on Windows": {
			fakeClipboardFormats{present: map[string]bool{clipboardFormatCloud: true}, flags: map[string]uint32{clipboardFormatCloud: 0}}, clipboardRejected,
		},
		"explicitly allowed copies are shared": {
			fakeClipboardFormats{present: map[string]bool{clipboardFormatHistory: true, clipboardFormatCloud: true}, flags: map[string]uint32{clipboardFormatHistory: 1, clipboardFormatCloud: 1}}, clipboardReady,
		},
		"one refusal outweighs an allowance": {
			fakeClipboardFormats{present: map[string]bool{clipboardFormatHistory: true, clipboardFormatCloud: true}, flags: map[string]uint32{clipboardFormatHistory: 1, clipboardFormatCloud: 0}}, clipboardRejected,
		},
		"a flag that cannot be read yet is retried, not guessed": {
			fakeClipboardFormats{present: map[string]bool{clipboardFormatHistory: true}, unreadable: true}, clipboardRetry,
		},
		"an exclusion needs no readable flag": {
			fakeClipboardFormats{present: map[string]bool{clipboardFormatExcludeMonitors: true, clipboardFormatHistory: true}, unreadable: true}, clipboardRejected,
		},
	} {
		if got := clipboardHostPrivacy(test.formats); got != test.want {
			t.Errorf("%s: got %v, want %v", name, got, test.want)
		}
	}
}

func TestClipboardBridgeNeverReadsAPrivateCopy(t *testing.T) {
	host, guest := net.Pipe()
	defer host.Close()
	defer guest.Close()
	sequence := uint32(0)
	shareable := clipboardRejected
	reads := 0
	var logs []string
	b := &clipBridge{
		pullConn:      host,
		sequence:      func() uint32 { return sequence },
		hostShareable: func() clipboardReadStatus { return shareable },
		readPaths:     func() ([]string, clipboardReadStatus) { reads++; return nil, clipboardUnsupported },
		readHost:      func() (clipItem, clipboardReadStatus) { reads++; return textItem("hunter2"), clipboardReady },
		log:           func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) },
	}
	received := make(chan string, 4)
	go func() {
		reader := bufio.NewReader(guest)
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			received <- line
		}
	}()
	nothingSent := func(what string) {
		t.Helper()
		select {
		case line := <-received:
			t.Fatalf("%s reached the guest: %q", what, line)
		case <-time.After(50 * time.Millisecond):
		}
	}

	// The password manager's copy (including at sequence 0): not read, not
	// sent, logged once without contents or format names, and not looked at
	// again while it stays on the clipboard.
	b.sendCurrentHost(host)
	nothingSent("a private copy")
	if reads != 0 {
		t.Fatalf("the private copy was read %d time(s)", reads)
	}
	if !b.lastSequenceKnown || b.lastSequence != 0 {
		t.Fatal("the private copy would be examined again on every poll")
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "private") {
		t.Fatalf("expected one private-skip log, got %v", logs)
	}
	for _, forbidden := range []string{"hunter2", clipboardFormatExcludeMonitors, clipboardFormatViewerIgnore, clipboardFormatHistory, clipboardFormatCloud} {
		if strings.Contains(logs[0], forbidden) {
			t.Fatalf("private-skip log leaked %q: %q", forbidden, logs[0])
		}
	}

	// Re-checking the same sequence (including after transfer negotiation
	// clears lastSequenceKnown) must not log again.
	b.sendCurrentHost(host)
	b.finishTransferNegotiation(host, true)
	if len(logs) != 1 {
		t.Fatalf("same private sequence logged %d times: %v", len(logs), logs)
	}

	// A flag that could not be read is neither shared, logged, nor given up on.
	sequence, shareable = 8, clipboardRetry
	b.sendCurrentHost(host)
	nothingSent("an unverified copy")
	if reads != 0 || b.lastSequence != 0 || len(logs) != 1 {
		t.Fatalf("an unverified copy was read (%d), consumed (sequence %d), or logged (%v)", reads, b.lastSequence, logs)
	}

	// A non-privacy rejection (for example, an oversized item) must not log a
	// private-copy skip.
	sequence, shareable = 9, clipboardReady
	b.readHost = func() (clipItem, clipboardReadStatus) { reads++; return clipItem{}, clipboardRejected }
	b.sendCurrentHost(host)
	if len(logs) != 1 {
		t.Fatalf("non-privacy rejection logged as private: %v", logs)
	}

	// A later private copy with a new sequence logs once more.
	sequence, shareable = 10, clipboardRejected
	b.sendCurrentHost(host)
	if len(logs) != 2 {
		t.Fatalf("new private sequence should log once, got %v", logs)
	}

	// The next ordinary copy goes through as before.
	sequence, shareable = 11, clipboardReady
	b.readHost = func() (clipItem, clipboardReadStatus) { reads++; return textItem("hello"), clipboardReady }
	b.sendCurrentHost(host)
	select {
	case line := <-received:
		if line != encodeClipFrame(textItem("hello")) {
			t.Fatalf("guest received %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("an ordinary copy after a private one was not sent")
	}
}
