package main

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
	"time"
)

type orphanScript struct {
	alive        bool
	confirm      bool
	confirmForce bool
	powerdownErr error
	// states are returned in order; the last one repeats.
	states []orphanState
	// afterQuit replaces the remaining states once quit is sent.
	afterQuit []orphanState
	calls     []string
	slept     time.Duration
}

func (s *orphanScript) runtime() orphanRuntime {
	return orphanRuntime{
		alive:   func() bool { s.calls = append(s.calls, "alive"); return s.alive },
		confirm: func() bool { s.calls = append(s.calls, "confirm"); return s.confirm },
		powerdown: func() error {
			s.calls = append(s.calls, "powerdown")
			return s.powerdownErr
		},
		state: func() orphanState {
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
		confirmForce: func() bool { s.calls = append(s.calls, "confirmForce"); return s.confirmForce },
		failed:       func() { s.calls = append(s.calls, "failed") },
		sleep:        func(d time.Duration) { s.slept += d },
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
			proceed: false, calls: []string{"alive", "confirm"},
		},
		"the guest shuts down by itself": {
			script:  orphanScript{alive: true, confirm: true, states: []orphanState{orphanRunning, orphanRunning, orphanGone}},
			proceed: true, clean: true, calls: []string{"alive", "confirm", "powerdown"},
			minSlept: 2 * orphanPollInterval, maxSleptTime: 2 * orphanPollInterval,
		},
		"a powered-off guest's QEMU is reaped": {
			script:  orphanScript{alive: true, confirm: true, states: []orphanState{orphanRunning, orphanGuestOff}, afterQuit: []orphanState{orphanGone}},
			proceed: true, clean: true, calls: []string{"alive", "confirm", "powerdown", "quit"},
		},
		"a hung guest is not stopped without asking": {
			script:  orphanScript{alive: true, confirm: true, states: []orphanState{orphanRunning}},
			proceed: false, calls: []string{"alive", "confirm", "powerdown", "confirmForce"},
			minSlept: orphanShutdownGrace, maxSleptTime: orphanShutdownGrace,
		},
		"a hung guest is stopped when the user agrees": {
			script:  orphanScript{alive: true, confirm: true, confirmForce: true, states: []orphanState{orphanRunning}, afterQuit: []orphanState{orphanRunning, orphanGone}},
			proceed: true, clean: false, calls: []string{"alive", "confirm", "powerdown", "confirmForce", "quit"},
			minSlept: orphanShutdownGrace,
		},
		"a QEMU that ignores quit stops the launch": {
			script:  orphanScript{alive: true, confirm: true, confirmForce: true, states: []orphanState{orphanRunning}},
			proceed: false, calls: []string{"alive", "confirm", "powerdown", "confirmForce", "quit", "failed"},
			minSlept: orphanShutdownGrace + orphanForceGrace, maxSleptTime: orphanShutdownGrace + orphanForceGrace,
		},
		"a shutdown that could not be requested is not called clean": {
			script:  orphanScript{alive: true, confirm: true, powerdownErr: errors.New("socket busy"), states: []orphanState{orphanGone}},
			proceed: true, clean: false, calls: []string{"alive", "confirm", "powerdown"},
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
