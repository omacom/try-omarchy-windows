package main

import (
	"errors"
	"fmt"
	"syscall"
)

type portBindProblem int

const (
	portBindOther portBindProblem = iota
	// Another process is listening on the port.
	portBindInUse
	// Windows refused the port without anyone listening: it lies in an
	// excluded range, which Hyper-V, WSL and Docker reserve at startup.
	portBindReserved
)

func classifyPortBind(err error) portBindProblem {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case errPortInUse:
			return portBindInUse
		case errPortDenied:
			return portBindReserved
		}
	}
	return portBindOther
}

// portBindMessage explains why a port the launcher cannot run without could
// not be opened. It never guesses that Try Omarchy is already running: only
// the lifecycle port says that, and only when someone is listening on it.
func portBindMessage(port int, err error) string {
	switch classifyPortBind(err) {
	case portBindInUse:
		return uiTextWith("fatal.port.in_use", map[string]string{"port": fmt.Sprint(port)})
	case portBindReserved:
		return uiTextWith("fatal.port.reserved", map[string]string{"port": fmt.Sprint(port)})
	default:
		return uiTextWith("fatal.port.unavailable", map[string]string{"port": fmt.Sprint(port), "error": err.Error()})
	}
}

// optionalPortReason is the cause given in the tray when a feature is off for
// this session because its port could not be opened.
func optionalPortReason(port int, err error) string {
	switch classifyPortBind(err) {
	case portBindInUse:
		return uiTextWith("tray.port.reason.in_use", map[string]string{"port": fmt.Sprint(port)})
	case portBindReserved:
		return uiTextWith("tray.port.reason.reserved", map[string]string{"port": fmt.Sprint(port)})
	default:
		return uiTextWith("tray.port.reason.other", map[string]string{"port": fmt.Sprint(port)})
	}
}
