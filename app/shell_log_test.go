package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSuspendLogFileReleasesTheFolderAndResumes(t *testing.T) {
	root := t.TempDir()
	vm := filepath.Join(root, "vm")
	if err := os.Mkdir(vm, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(vm, "shell.log")
	log, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	console, err := os.Create(filepath.Join(root, "console"))
	if err != nil {
		t.Fatal(err)
	}
	defer console.Close()
	stderr := log
	fmt.Fprintln(log, "before")
	original := log

	resume := suspendLogFile(&log, &stderr, console)
	if log != nil {
		t.Fatal("the log stayed open")
	}
	// The handle itself must be closed, not just forgotten: an open handle
	// is what keeps Windows from renaming the folder.
	if _, err := original.WriteString("late\n"); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("the log handle is still open after suspend: %v", err)
	}
	if stderr != console {
		t.Fatal("stderr still points at the closed log")
	}
	// What a snapshot restore does: move vm aside and put another in place.
	// On Windows the first rename fails while shell.log is open.
	if err := os.Rename(vm, filepath.Join(root, "vm.previous")); err != nil {
		t.Fatalf("vm could not be moved with the log suspended: %v", err)
	}
	if err := os.Mkdir(vm, 0o755); err != nil {
		t.Fatal(err)
	}

	resume()
	if log == nil {
		t.Fatal("the log was not reopened")
	}
	defer log.Close()
	if stderr != log {
		t.Fatal("stderr did not follow the reopened log")
	}
	fmt.Fprintln(log, "after")
	reopened := log
	resume() // a second call must not leak or replace the handle
	if log != reopened {
		t.Fatal("a second resume opened the log again")
	}
	fmt.Fprintln(stderr, "panic trace")
	restored, err := os.ReadFile(path)
	if err != nil || string(restored) != "after\npanic trace\n" {
		t.Fatalf("restored vm log = %q %v", restored, err)
	}
	kept, err := os.ReadFile(filepath.Join(root, "vm.previous", "shell.log"))
	if err != nil || string(kept) != "before\n" {
		t.Fatalf("previous vm log = %q %v", kept, err)
	}
}

func TestSuspendLogFileWithoutALog(t *testing.T) {
	var log *os.File
	stderr := os.Stderr
	resume := suspendLogFile(&log, &stderr, os.Stderr)
	resume()
	if log != nil || stderr != os.Stderr {
		t.Fatal("a missing log was invented")
	}
}

func TestSuspendLogFileLeavesAnUnrelatedStderrAlone(t *testing.T) {
	root := t.TempDir()
	log, err := os.Create(filepath.Join(root, "shell.log"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.Create(filepath.Join(root, "other"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	stderr := other
	resume := suspendLogFile(&log, &stderr, os.Stderr)
	if stderr != other {
		t.Fatal("stderr was redirected although it was not the log")
	}
	resume()
	defer log.Close()
	if stderr != other {
		t.Fatal("stderr was pointed at the log on resume")
	}
}

// If the folder is gone when the log should come back, the launcher carries
// on without a log file. stderr must stay usable, not become a nil file.
func TestSuspendLogFileSurvivesAMissingFolder(t *testing.T) {
	root := t.TempDir()
	vm := filepath.Join(root, "vm")
	if err := os.Mkdir(vm, 0o755); err != nil {
		t.Fatal(err)
	}
	log, err := os.Create(filepath.Join(vm, "shell.log"))
	if err != nil {
		t.Fatal(err)
	}
	console, err := os.Create(filepath.Join(root, "console"))
	if err != nil {
		t.Fatal(err)
	}
	defer console.Close()
	stderr := log
	resume := suspendLogFile(&log, &stderr, console)
	if err := os.RemoveAll(vm); err != nil {
		t.Fatal(err)
	}
	resume()
	if log != nil {
		log.Close()
		t.Fatal("a log was opened in a folder that no longer exists")
	}
	if stderr != console {
		t.Fatalf("stderr was left as %v", stderr)
	}
}
