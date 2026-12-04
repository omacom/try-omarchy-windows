package main

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
)

func TestQemuInheritsWaitableLauncherHandle(t *testing.T) {
	const childEnv = "TRY_OMARCHY_TEST_LAUNCHER_HANDLE_CHILD"
	if os.Getenv(childEnv) == "1" {
		value := os.Getenv("TRYOMARCHY_LAUNCHER_HANDLE")
		handle, err := strconv.ParseUint(value, 10, 64)
		if err != nil || handle == 0 {
			t.Fatalf("child did not inherit a launcher handle: %q (%v)", value, err)
		}
		result, err := syscall.WaitForSingleObject(syscall.Handle(handle), 0)
		if err != nil || result != syscall.WAIT_TIMEOUT {
			t.Fatalf("waiting on the live launcher returned %d, %v", result, err)
		}
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestQemuInheritsWaitableLauncherHandle$")
	cmd.Env = append(os.Environ(), childEnv+"=1")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := startQemuWithLauncherHandle(cmd); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("child handle check: %v", err)
	}
}
