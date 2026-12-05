package main

import (
	"os/exec"
	"strconv"
	"syscall"
)

func startQemuWithLauncherHandle(cmd *exec.Cmd) error {
	const handleEnv = "TRYOMARCHY_LAUNCHER_HANDLE"
	// An inherited handle stays tied to this launcher even if Windows reuses
	// its PID before QEMU finishes starting. Give QEMU only the right to wait.
	self, err := syscall.GetCurrentProcess()
	if err == nil {
		var handle syscall.Handle
		err = syscall.DuplicateHandle(self, self, self, &handle, syscall.SYNCHRONIZE, true, 0)
		if err == nil {
			defer syscall.CloseHandle(handle)
			if cmd.SysProcAttr == nil {
				cmd.SysProcAttr = &syscall.SysProcAttr{}
			}
			cmd.SysProcAttr.AdditionalInheritedHandles = append(cmd.SysProcAttr.AdditionalInheritedHandles, handle)
			cmd.Env = append(cmd.Env, handleEnv+"="+strconv.FormatUint(uint64(handle), 10))
			return cmd.Start()
		}
	}
	// Keep the VM usable if Windows refuses the duplicate. The existing
	// orphan recovery on the next launch can still request a guest shutdown.
	logf("could not give QEMU a launcher exit handle: %v", err)
	cmd.Env = append(cmd.Env, handleEnv+"=")
	return cmd.Start()
}
