//go:build windows

package main

import "syscall"

const (
	errPortInUse  = syscall.Errno(10048) // WSAEADDRINUSE
	errPortDenied = syscall.Errno(10013) // WSAEACCES
)
