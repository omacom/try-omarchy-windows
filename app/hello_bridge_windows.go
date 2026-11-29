//go:build windows

package main

import "net"

// runHelloBridge serves Windows Hello requests from QEMU's authentication
// chardev. It is optional: without its port Omarchy starts and signs in with
// a password.
func runHelloBridge() {
	listener, err := net.Listen("tcp", qemuBridgeAddress(helloBridgePort))
	if err != nil {
		message := uiTextWith("tray.port.authentication", map[string]string{"reason": optionalPortReason(helloBridgePort, err)})
		logf("Windows Hello: %s (%v)", message, err)
		showTrayNotice(uiText("tray.port.title"), message)
		return
	}
	logf("Windows Hello: guest port listening on %s", listener.Addr())
	// Only this launcher's QEMU chardev may ask for prompts or change the
	// enrollment. The gate admits it by being QEMU's first connection, not by
	// happening to hold the only slot; see serveQEMUBridge.
	go acceptQEMUBridge(listener, "Windows Hello", func(conn net.Conn) {
		if err := serveHelloBridge(conn, approveHelloRequest); err != nil {
			logf("Windows Hello: guest request rejected: %v", err)
		}
	})
}
