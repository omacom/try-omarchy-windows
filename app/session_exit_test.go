package main

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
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

func TestPowerdownGuestResumesStoppedCPUs(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    string
		failOn    string
		wantCalls []string
		wantErr   bool
	}{
		{
			name:      "running guest powers down directly",
			status:    "running",
			wantCalls: []string{"query-status", "system_powerdown"},
		},
		{
			name:      "paused guest continues before powerdown",
			status:    "paused",
			wantCalls: []string{"query-status", "cont", "system_powerdown"},
		},
		{
			name:      "disk-paused guest continues before powerdown",
			status:    "io-error",
			wantCalls: []string{"query-status", "cont", "system_powerdown"},
		},
		{
			name:      "already shut down guest skips cont",
			status:    "shutdown",
			wantCalls: []string{"query-status", "system_powerdown"},
		},
		{
			name:      "query-status failure aborts",
			status:    "io-error",
			failOn:    "query-status",
			wantCalls: []string{"query-status"},
			wantErr:   true,
		},
		{
			name:      "cont failure aborts before powerdown",
			status:    "io-error",
			failOn:    "cont",
			wantCalls: []string{"query-status", "cont"},
			wantErr:   true,
		},
		{
			name:      "system_powerdown failure is returned",
			status:    "io-error",
			failOn:    "system_powerdown",
			wantCalls: []string{"query-status", "cont", "system_powerdown"},
			wantErr:   true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			err := powerdownGuest(func(command string, result any) error {
				calls = append(calls, command)
				if command == tc.failOn {
					return errors.New("boom")
				}
				if command == "query-status" {
					state, ok := result.(*vmRuntimeStatus)
					if !ok {
						t.Fatalf("query-status result type = %T", result)
					}
					state.Status = tc.status
					state.Running = tc.status == "running"
				}
				return nil
			})
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v wantErr=%t", err, tc.wantErr)
			}
			if !slices.Equal(calls, tc.wantCalls) {
				t.Fatalf("calls = %v, want %v", calls, tc.wantCalls)
			}
		})
	}
}

// Both Windows graceful-shutdown paths (end-session in closeguard.go and
// orphan cleanup in orphan_runtime_windows.go) must go through powerdownGuest
// so a disk-paused ("io-error") or sleep-paused guest is resumed before ACPI
// powerdown.
func TestWindowsPowerdownPathsUsePowerdownGuest(t *testing.T) {
	for _, tc := range []struct {
		file string
		fn   string
	}{
		{"closeguard.go", "finishEndSession"},
		{"orphan_runtime_windows.go", "settleOrphanedRuntime"},
	} {
		t.Run(tc.file+":"+tc.fn, func(t *testing.T) {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, tc.file, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			foundFn := false
			calledHelper := false
			directPowerdown := false
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Name.Name != tc.fn {
					continue
				}
				foundFn = true
				ast.Inspect(fn.Body, func(node ast.Node) bool {
					switch n := node.(type) {
					case *ast.CallExpr:
						if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "powerdownGuest" {
							calledHelper = true
						}
					case *ast.BasicLit:
						if n.Kind == token.STRING && n.Value == `"system_powerdown"` {
							directPowerdown = true
						}
					}
					return true
				})
			}
			if !foundFn {
				t.Fatalf("%s not found in %s", tc.fn, tc.file)
			}
			if !calledHelper {
				t.Fatalf("%s in %s does not call powerdownGuest", tc.fn, tc.file)
			}
			if directPowerdown {
				t.Fatalf("%s in %s sends system_powerdown directly instead of via powerdownGuest", tc.fn, tc.file)
			}
		})
	}
}
