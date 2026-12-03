//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A snapshot restore moves the vm folder aside. Windows refuses that while
// the launcher holds vm\shell.log open, which made every restore started
// from the unclean-shutdown question fail.
func TestSnapshotRestoreCanMoveVMOnceTheLogIsSuspended(t *testing.T) {
	root := t.TempDir()
	vm := filepath.Join(root, "vm")
	if err := os.Mkdir(vm, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vm, "disk.raw"), []byte("disk"), 0o600); err != nil {
		t.Fatal(err)
	}
	log, err := os.OpenFile(filepath.Join(vm, "shell.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	stderr := log
	moved := filepath.Join(root, ".snapshot-rollback", "vm")
	if err := os.Mkdir(filepath.Dir(moved), 0o700); err != nil {
		t.Fatal(err)
	}

	// The failure itself, with a single rename so the test does not wait
	// through the retries a real restore makes.
	if err := os.Rename(vm, moved); err == nil {
		t.Fatal("Windows moved a folder holding an open file; this test no longer shows the failure")
	}

	resume := suspendLogFile(&log, &stderr, os.Stderr)
	if err := publishMoveDirectory(vm, moved); err != nil {
		t.Fatalf("vm could not be moved with the log suspended: %v", err)
	}
	// The restore then publishes the snapshot's vm in its place.
	if err := os.Mkdir(vm, 0o755); err != nil {
		t.Fatal(err)
	}
	resume()
	if log == nil {
		t.Fatal("the log was not reopened in the restored vm folder")
	}
	defer log.Close()
	if _, err := os.Stat(filepath.Join(vm, "shell.log")); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(moved, "disk.raw")); err != nil || string(data) != "disk" {
		t.Fatalf("the previous vm was not kept intact: %q %v", data, err)
	}
}
