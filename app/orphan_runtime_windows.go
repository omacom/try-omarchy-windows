//go:build windows

package main

import (
	"context"
	"time"
)

// orphanShutDownCleanly is set when this launch found Omarchy still running
// without a launcher and the guest shut down by itself when asked.
var orphanShutDownCleanly bool

// settleOrphanedRuntime deals with a QEMU whose launcher is gone. It returns
// false when the launch must stop here, leaving everything as it is.
func settleOrphanedRuntime() bool {
	var client *qmpClient
	defer func() {
		if client != nil {
			client.Close()
		}
	}()
	// The dead launcher's connections are gone, so the tools socket is free.
	call := func(command string, result any) error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if client == nil {
			connected, err := dialQMPControl(ctx, qmpToolsPort)
			if err != nil {
				return err
			}
			client = connected
		}
		err := client.Call(ctx, command, nil, result)
		if err != nil {
			client.Close()
			client = nil
		}
		return err
	}
	runtime := orphanRuntime{
		alive: qmpControlAnswering,
		confirm: func() bool {
			logf("startup: Omarchy is still running without a launcher")
			return msgBox(uiText("startup.orphan.confirm"), mbYesNo|mbIconQuestion) == idYes
		},
		powerdown: func() error {
			var status vmRuntimeStatus
			if err := call("query-status", &status); err != nil {
				return err
			}
			// A launcher that died while the guest was paused for host sleep
			// left it paused, and a paused guest cannot shut down.
			if status.Status == "paused" {
				if err := call("cont", nil); err != nil {
					return err
				}
			}
			return call("system_powerdown", nil)
		},
		state: func() orphanState {
			var status vmRuntimeStatus
			if err := call("query-status", &status); err != nil {
				if !qmpControlAnswering() {
					return orphanGone
				}
				return orphanRunning
			}
			if status.Status == "shutdown" {
				return orphanGuestOff
			}
			return orphanRunning
		},
		quit: func() error { return call("quit", nil) },
		confirmForce: func() bool {
			return msgBox(uiText("startup.orphan.force"), mbYesNo|mbIconQuestion|mbDefbutton2) == idYes
		},
		failed: func() { errorBox(uiText("startup.orphan.failed")) },
		sleep:  time.Sleep,
	}
	proceed, clean := runtime.resolve()
	orphanShutDownCleanly = clean
	if proceed && clean {
		logf("startup: the leftover Omarchy shut down cleanly")
	}
	return proceed
}
