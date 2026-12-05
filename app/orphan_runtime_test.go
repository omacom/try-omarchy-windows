package main

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type orphanScript struct {
	cleanExit    bool
	alive        bool
	confirm      bool
	confirmForce bool
	powerdownErr error
	// states are returned in order; the last one repeats.
	states []orphanState
	// afterQuit replaces the remaining states once quit is sent.
	afterQuit []orphanState
	// stateCost and confirmForceCost advance the fake clock to model slow QMP
	// calls and time spent waiting for the user to answer a prompt.
	stateCost        time.Duration
	confirmForceCost time.Duration
	calls            []string
	slept            time.Duration
	clock            time.Time
	forceAt          time.Duration
	failedAt         time.Duration
}

func (s *orphanScript) runtime() orphanRuntime {
	start := time.Unix(1_700_000_000, 0)
	s.clock = start
	return orphanRuntime{
		cleanExit: func() bool { return s.cleanExit },
		alive:     func() bool { s.calls = append(s.calls, "alive"); return s.alive },
		confirm:   func() bool { s.calls = append(s.calls, "confirm"); return s.confirm },
		powerdown: func() error {
			s.calls = append(s.calls, "powerdown")
			return s.powerdownErr
		},
		state: func() orphanState {
			s.clock = s.clock.Add(s.stateCost)
			state := s.states[0]
			if len(s.states) > 1 {
				s.states = s.states[1:]
			}
			return state
		},
		quit: func() error {
			s.calls = append(s.calls, "quit")
			if s.afterQuit != nil {
				s.states, s.afterQuit = s.afterQuit, nil
			}
			return nil
		},
		confirmForce: func() bool {
			s.forceAt = s.clock.Sub(start)
			s.calls = append(s.calls, "confirmForce")
			s.clock = s.clock.Add(s.confirmForceCost)
			return s.confirmForce
		},
		failed: func() {
			s.failedAt = s.clock.Sub(start)
			s.calls = append(s.calls, "failed")
		},
		now:   func() time.Time { return s.clock },
		sleep: func(d time.Duration) { s.slept += d; s.clock = s.clock.Add(d) },
	}
}

func TestOrphanRuntimeResolution(t *testing.T) {
	for name, test := range map[string]struct {
		script                 orphanScript
		proceed, clean         bool
		calls                  []string
		minSlept, maxSleptTime time.Duration
	}{
		"nothing is running": {
			script:  orphanScript{},
			proceed: true, calls: []string{"alive"},
		},
		"the user keeps Omarchy running": {
			script:  orphanScript{alive: true},
			proceed: false, calls: []string{"alive", "confirm", "alive"},
		},
		"the guest shuts down by itself": {
			script:  orphanScript{cleanExit: true, alive: true, confirm: true, states: []orphanState{orphanRunning, orphanRunning, orphanGone}},
			proceed: true, clean: true, calls: []string{"alive", "confirm", "alive", "powerdown"},
			minSlept: 2 * orphanPollInterval, maxSleptTime: 2 * orphanPollInterval,
		},
		"a powered-off guest's QEMU is reaped": {
			script:  orphanScript{cleanExit: true, alive: true, confirm: true, states: []orphanState{orphanRunning, orphanGuestOff}, afterQuit: []orphanState{orphanGone}},
			proceed: true, clean: true, calls: []string{"alive", "confirm", "alive", "powerdown", "quit"},
		},
		"a hung guest is not stopped without asking": {
			script:  orphanScript{alive: true, confirm: true, states: []orphanState{orphanRunning}},
			proceed: false, calls: []string{"alive", "confirm", "alive", "powerdown", "confirmForce", "alive"},
			minSlept: orphanShutdownGrace, maxSleptTime: orphanShutdownGrace,
		},
		"a hung guest is stopped when the user agrees": {
			script:  orphanScript{alive: true, confirm: true, confirmForce: true, states: []orphanState{orphanRunning}, afterQuit: []orphanState{orphanRunning, orphanGone}},
			proceed: true, clean: false, calls: []string{"alive", "confirm", "alive", "powerdown", "confirmForce", "alive", "quit"},
			minSlept: orphanShutdownGrace,
		},
		"a QEMU that ignores quit stops the launch": {
			script:  orphanScript{alive: true, confirm: true, confirmForce: true, states: []orphanState{orphanRunning}},
			proceed: false, calls: []string{"alive", "confirm", "alive", "powerdown", "confirmForce", "alive", "quit", "failed"},
			minSlept: orphanShutdownGrace + orphanForceGrace, maxSleptTime: orphanShutdownGrace + orphanForceGrace,
		},
		"a shutdown that could not be requested is not called clean": {
			script:  orphanScript{alive: true, confirm: true, powerdownErr: errors.New("socket busy"), states: []orphanState{orphanGone}},
			proceed: true, clean: false, calls: []string{"alive", "confirm", "alive", "powerdown"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			script := test.script
			if script.states == nil {
				script.states = []orphanState{orphanGone}
			}
			proceed, clean := script.runtime().resolve()
			if proceed != test.proceed || clean != test.clean {
				t.Fatalf("proceed=%t clean=%t, want %t %t", proceed, clean, test.proceed, test.clean)
			}
			if !slices.Equal(script.calls, test.calls) {
				t.Fatalf("steps = %v, want %v", script.calls, test.calls)
			}
			if script.slept < test.minSlept || test.maxSleptTime != 0 && script.slept > test.maxSleptTime {
				t.Fatalf("waited %s, want between %s and %s", script.slept, test.minSlept, test.maxSleptTime)
			}
		})
	}
}

func TestOrphanRuntimeFallbackAfterAcknowledgedPowerdown(t *testing.T) {
	const relaunchDelay = 5 * time.Second
	script := orphanScript{alive: true, confirm: true}
	rt := script.runtime()
	rt.state = func() orphanState {
		if script.slept >= orphanShutdownGrace-relaunchDelay {
			return orphanGone
		}
		return orphanRunning
	}
	if proceed, clean := rt.resolve(); !proceed || clean {
		t.Fatalf("after runtime fallback: proceed=%t clean=%t, want true false", proceed, clean)
	}
	if want := []string{"alive", "confirm", "alive", "powerdown"}; !slices.Equal(script.calls, want) {
		t.Fatalf("steps = %v, want %v", script.calls, want)
	}
}

func TestOrphanRuntimeRechecksAfterDeclinedShutdown(t *testing.T) {
	script := orphanScript{alive: true}
	rt := script.runtime()
	rt.confirm = func() bool {
		script.alive = false
		return false
	}
	if proceed, clean := rt.resolve(); !proceed || clean {
		t.Fatalf("after runtime disappeared during prompt: proceed=%t clean=%t, want true false", proceed, clean)
	}
}

func TestOrphanRuntimeWaitsByWallClock(t *testing.T) {
	script := orphanScript{
		alive:            true,
		confirm:          true,
		confirmForce:     true,
		states:           []orphanState{orphanRunning},
		stateCost:        5 * time.Second,
		confirmForceCost: 30 * time.Second,
	}
	proceed, clean := script.runtime().resolve()
	if proceed || clean {
		t.Fatalf("proceed=%t clean=%t, want false false", proceed, clean)
	}
	wantCalls := []string{"alive", "confirm", "alive", "powerdown", "confirmForce", "alive", "quit", "failed"}
	if !slices.Equal(script.calls, wantCalls) {
		t.Fatalf("steps = %v, want %v", script.calls, wantCalls)
	}
	// Each state() call spends 5s (the QMP timeout), so the 90s shutdown grace
	// must trigger on wall-clock time instead of after 180 slow polls (~17m).
	maxGrace := orphanShutdownGrace + script.stateCost + orphanPollInterval
	if script.forceAt < orphanShutdownGrace || script.forceAt >= maxGrace {
		t.Fatalf("confirmForce appeared at %s, want [%s, %s)", script.forceAt, orphanShutdownGrace, maxGrace)
	}
	// The 20s force-stop grace starts after the user answers confirmForce and
	// also follows wall-clock time.
	forceElapsed := script.failedAt - (script.forceAt + script.confirmForceCost)
	maxForce := orphanForceGrace + script.stateCost + orphanPollInterval
	if forceElapsed < orphanForceGrace || forceElapsed >= maxForce {
		t.Fatalf("failed appeared %s after confirmForce, want [%s, %s)", forceElapsed, orphanForceGrace, maxForce)
	}
	// A nil now defaults to time.Now instead of panicking.
	rt := orphanRuntime{
		cleanExit: func() bool { return true },
		alive:     func() bool { return true },
		confirm:   func() bool { return true },
		powerdown: func() error { return nil },
		state:     func() orphanState { return orphanGone },
		sleep:     func(time.Duration) {},
	}
	if proceed, clean := rt.resolve(); !proceed || !clean {
		t.Fatalf("default clock: proceed=%t clean=%t, want true true", proceed, clean)
	}
}

func writeRuntimeExitLog(t *testing.T, runID, log string) string {
	t.Helper()
	dir := t.TempDir()
	vm := filepath.Join(dir, "vm")
	if err := os.Mkdir(vm, 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeGuestExit(dir, guestExitRecord{Reason: guestExitRunning, RunID: runID}); err != nil {
		t.Fatal(err)
	}
	if log != "" {
		if err := os.WriteFile(filepath.Join(vm, "qemu-stderr.log"), []byte(log), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return vm
}

func TestRuntimeReportedCleanExit(t *testing.T) {
	for label, test := range map[string]struct {
		runID string
		log   string
		clean bool
	}{
		"clean":    {"CURRENT", "warning\nTry Omarchy: guest shutdown completed CURRENT\r\n", true},
		"fallback": {"CURRENT", "guest did not shut down within 90 seconds of launcher exit\n", false},
		"partial":  {"CURRENT", "Try Omarchy: guest shutdown complete", false},
		"missing":  {"CURRENT", "", false},
		"legacy":   {"", "Try Omarchy: guest shutdown completed\n", false},
	} {
		t.Run(label, func(t *testing.T) {
			vm := writeRuntimeExitLog(t, test.runID, test.log)
			if got := runtimeReportedCleanExit(vm); got != test.clean {
				t.Fatalf("runtimeReportedCleanExit() = %v, want %v", got, test.clean)
			}
		})
	}
}

func TestRuntimeReportedCleanExitAfterOversizedDiagnostic(t *testing.T) {
	const marker = "Try Omarchy: guest shutdown completed CURRENT\n"
	longLine := strings.Repeat("x", 64<<10)
	if !runtimeReportedCleanExit(writeRuntimeExitLog(t, "CURRENT", longLine+"\n"+marker)) {
		t.Fatal("oversized diagnostic hid the clean-exit marker")
	}
	if runtimeReportedCleanExit(writeRuntimeExitLog(t, "CURRENT", longLine+marker)) {
		t.Fatal("suffix of an oversized diagnostic was mistaken for a marker")
	}
}

func TestRuntimeReportedCleanExitRejectsStaleMarker(t *testing.T) {
	log := "Try Omarchy: guest shutdown completed\nTry Omarchy: guest shutdown completed OLD\n"
	if runtimeReportedCleanExit(writeRuntimeExitLog(t, "NEW", log)) {
		t.Fatal("an earlier run's clean-exit marker suppressed recovery for the running guest")
	}

	vm := writeRuntimeExitLog(t, "NEW", "Try Omarchy: guest shutdown completed OLD\n")
	// The decoder can extract a run ID even when another field is invalid.
	if err := os.WriteFile(filepath.Join(filepath.Dir(vm), guestExitFilename),
		[]byte(`{"clean":"invalid","reason":"running","runId":"OLD"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if runtimeReportedCleanExit(vm) {
		t.Fatal("a malformed exit record validated a clean-exit marker")
	}
}

// main must look for a leftover runtime as soon as it owns the lifecycle
// port, before any step that reads or changes update state, payloads or the
// disk. A live QEMU still has those files open.
func TestMainSettlesAnOrphanedRuntimeBeforeTouchingTheInstallation(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	first := map[string]token.Pos{}
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Name.Name != "main" {
			continue
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if name, ok := call.Fun.(*ast.Ident); ok {
				if _, seen := first[name.Name]; !seen {
					first[name.Name] = call.Pos()
				}
			}
			return true
		})
	}
	check, ok := first["settleOrphanedRuntime"]
	if !ok {
		t.Fatal("main does not check for an orphaned runtime")
	}
	listener, ok := first["runLifecycleListener"]
	if !ok || listener > check {
		t.Fatal("the orphan check must follow the lifecycle listener: only the instance that owns the port may stop a running Omarchy")
	}
	var early []string
	for _, step := range []string{
		"prepareMovedLocation", "resolveStandardDataDirectory", "recoverCheckpointRollback",
		"recoverLauncherUpdate", "runRecoveryUI", "writeVMBackupProgress", "restoreVMBackupProgress",
		"rollbackPendingPayloadUpdates", "pinCheckpointBoot", "ensureGuest", "ensureRuntime",
		"preparePortablePayloadTransition", "prepareDisk", "supervise",
	} {
		position, ok := first[step]
		if !ok {
			t.Fatalf("main no longer calls %s; update this test", step)
		}
		if position < check {
			early = append(early, step)
		}
	}
	if len(early) > 0 {
		t.Fatalf("these run before the orphaned runtime check: %s", strings.Join(early, ", "))
	}
}
