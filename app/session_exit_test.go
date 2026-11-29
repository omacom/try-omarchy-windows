package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEndSessionSingleBudget(t *testing.T) {
	if endSessionBudget <= 4*time.Second || endSessionBudget > 25*time.Second {
		t.Fatal("budget must allow guest shutdown and stay within 25 seconds")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	started := time.Now()
	clean := endGuestSession(ctx, func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(25 * time.Millisecond):
			return nil
		}
	}, func() bool { return false })
	if clean || time.Since(started) > 200*time.Millisecond {
		t.Fatal("unbounded end-session wait")
	}
	if ctx.Err() == nil {
		t.Fatal("request acknowledgement mistaken for clean shutdown")
	}
}

func TestEndSessionCleanAndFailure(t *testing.T) {
	clean := false
	if !endGuestSession(context.Background(), func(context.Context) error { clean = true; return nil }, func() bool { return clean }) {
		t.Fatal("lost clean exit")
	}
	clean = false
	if endGuestSession(context.Background(), func(context.Context) error { return errors.New("offline") }, func() bool { return clean }) {
		t.Fatal("failed request recorded clean")
	}
	clean = true
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if !endGuestSession(ctx, func(context.Context) error { t.Fatal("powered down an absent guest"); return nil }, func() bool { return clean }) {
		t.Fatal("missing already clean exit")
	}
}

func TestGuestExitRecordRecovery(t *testing.T) {
	dir := t.TempDir()
	if unclean, err := previousGuestExitUnclean(dir); err != nil || unclean {
		t.Fatalf("first launch: %t %v", unclean, err)
	}
	for _, clean := range []bool{false, true, false} {
		if err := recordGuestExit(dir, clean, "test"); err != nil {
			t.Fatal(err)
		}
		if unclean, err := previousGuestExitUnclean(dir); err != nil || unclean == clean {
			t.Fatalf("clean=%t unclean=%t error=%v", clean, unclean, err)
		}
	}
}

func TestCleanExitRequiresGuestShutdown(t *testing.T) {
	for _, tc := range []struct {
		line  string
		clean bool
	}{
		{`{"event":"SHUTDOWN","data":{"guest":true,"reason":"guest-shutdown"}}`, true},
		{`{"event":"SHUTDOWN","data":{"guest":true,"reason":"guest-reset"}}`, true},
		{`{"event":"SHUTDOWN","data":{"guest":false,"reason":"host-qmp-quit"}}`, false},
		{`{"event":"SHUTDOWN"}`, false},
		{`{"return":{}}`, false},
	} {
		if got := cleanGuestShutdown(tc.line); got != tc.clean {
			t.Fatalf("%s: clean=%t", tc.line, got)
		}
	}
}

// A launch that ended before the guest was under supervision, or that the
// user cancelled, is not a session that was cut short.
func TestStartupExitsAreNotUncleanShutdowns(t *testing.T) {
	dir := t.TempDir()
	for reason, want := range map[string]bool{
		guestExitStarting:  false,
		guestExitCancelled: false,
		guestExitRunning:   true,
		"":                 true,
		"host-qmp-quit":    true,
	} {
		if err := recordGuestExit(dir, false, reason); err != nil {
			t.Fatal(err)
		}
		if unclean, err := previousGuestExitUnclean(dir); err != nil || unclean != want {
			t.Fatalf("reason %q: unclean=%t error=%v, want %t", reason, unclean, err, want)
		}
	}
	if err := recordGuestExit(dir, true, guestExitRunning); err != nil {
		t.Fatal(err)
	}
	if unclean, _ := previousGuestExitUnclean(dir); unclean {
		t.Fatal("a clean exit was reported unclean")
	}
}

func TestSnapshotRecoveryIsOfferedOnlyWithASnapshot(t *testing.T) {
	dir := t.TempDir()
	if err := recordGuestExit(dir, false, guestExitRunning); err != nil {
		t.Fatal(err)
	}
	if offer, err := offerSnapshotRecovery(dir); err != nil || offer {
		t.Fatalf("offered recovery without a snapshot: %t %v", offer, err)
	}
	// List reports every valid snapshot folder, damaged ones included, and a
	// damaged snapshot is still worth opening the tools for.
	id := "0123456789abcdef0123456789abcdef"
	if !validCheckpointID(id) {
		t.Fatal("fixture snapshot ID is invalid")
	}
	if err := os.MkdirAll(filepath.Join(dir, "checkpoints", id), 0o700); err != nil {
		t.Fatal(err)
	}
	if offer, err := offerSnapshotRecovery(dir); err != nil || !offer {
		t.Fatalf("recovery not offered with a snapshot: %t %v", offer, err)
	}
	if err := recordGuestExit(dir, false, guestExitStarting); err != nil {
		t.Fatal(err)
	}
	if offer, err := offerSnapshotRecovery(dir); err != nil || offer {
		t.Fatalf("offered recovery after a launch that never ran: %t %v", offer, err)
	}
	if err := recordGuestExit(dir, true, "guest-shutdown"); err != nil {
		t.Fatal(err)
	}
	if offer, err := offerSnapshotRecovery(dir); err != nil || offer {
		t.Fatalf("offered recovery after a clean shutdown: %t %v", offer, err)
	}
}

// A snapshot store that cannot be read is reported. It must not be taken for
// "no snapshots", which would silently skip the question.
func TestSnapshotRecoveryReportsAnUnreadableStore(t *testing.T) {
	dir := t.TempDir()
	if err := recordGuestExit(dir, false, guestExitRunning); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "checkpoints"), []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	if offer, err := offerSnapshotRecovery(dir); err == nil || offer {
		t.Fatalf("unreadable snapshot store: offer=%t err=%v", offer, err)
	}
}
