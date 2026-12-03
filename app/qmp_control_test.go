package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQMPControlPreservesUnexpectedFiles(t *testing.T) {
	dir, err := os.MkdirTemp(os.TempDir(), "tom-ipc-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	previous := qmpControlDirectory
	qmpControlDirectory = func() (string, error) { return dir, nil }
	defer func() { qmpControlDirectory = previous }()
	path, err := qmpControlPath(qmpToolsPort)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("unrelated file"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareQMPControl(); err == nil {
		t.Fatal("replaced a non-socket file")
	}
	got, _ := os.ReadFile(path)
	if string(got) != "unrelated file" {
		t.Fatal("changed unrelated file")
	}
	if _, err := qmpControlPath(12345); err == nil {
		t.Fatal("accepted unknown role")
	}
	qmpControlDirectory = func() (string, error) { return filepath.Join(dir, strings.Repeat("x", 120)), nil }
	if _, err := qmpControlPath(qmpToolsPort); err == nil {
		t.Fatal("accepted an unusable control path")
	}
}

func TestQemuControlArgumentsUsePrivateSockets(t *testing.T) {
	cfg := &config{qmpDir: filepath.Join("private,controls"), memMiB: 2048, cpus: 2, guestDir: "guest", vmDir: "vm", disk: "disk.raw", diskFormat: "raw", audio: "none"}
	args := buildQemuArgs(cfg, "root=/dev/vda")
	count := 0
	for index, arg := range args {
		if arg != "-qmp" {
			continue
		}
		count++
		value := args[index+1]
		if !strings.HasPrefix(value, "unix:private,,controls") || strings.Contains(value, "tcp:") {
			t.Fatalf("guest-accessible control interface: %s", value)
		}
	}
	if count != len(platformQMPControlRoles()) {
		t.Fatalf("expected %d private control channels, got %d", len(platformQMPControlRoles()), count)
	}
}

func TestQMPControlAnsweringFindsOnlyALiveRuntime(t *testing.T) {
	dir, err := os.MkdirTemp(os.TempDir(), "tom-ipc-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	previous := qmpControlDirectory
	qmpControlDirectory = func() (string, error) { return dir, nil }
	defer func() { qmpControlDirectory = previous }()

	if qmpControlAnswering() {
		t.Fatal("an empty control folder was taken for a running Omarchy")
	}
	path, err := qmpControlPath(qmpSupPort)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not a socket"), 0600); err != nil {
		t.Fatal(err)
	}
	if qmpControlAnswering() {
		t.Fatal("an ordinary file was taken for a running Omarchy")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	// A QEMU whose launcher died still listens on its control sockets.
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	listener.(*net.UnixListener).SetUnlinkOnClose(false)
	if !qmpControlAnswering() {
		listener.Close()
		t.Fatal("a listening control socket was not found")
	}

	// After QEMU exits the socket file stays behind but nobody answers.
	listener.Close()
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("fixture lost the stale socket file: %v", err)
	}
	if qmpControlAnswering() {
		t.Fatal("a stale socket file was taken for a running Omarchy")
	}
}
