package main

import (
	"flag"
	"os"
	"path/filepath"
)

const qemuExecutable = "qemu-system-x86_64w.exe"

// registerRuntimeOverride adds -winq. It has no default: a folder such as
// C:\WINQ-EMU can be created by any signed-in user, so a QEMU found there must
// never run in place of the SHA256-verified runtime unless the user named it.
func registerRuntimeOverride(flags *flag.FlagSet, cfg *config) {
	flags.StringVar(&cfg.winqEmu, "winq", "", "use this WINQ-EMU folder instead of the verified bundled runtime (development)")
}

// externalRuntimeQEMU returns the QEMU of the WINQ-EMU tree the user named
// with -winq. An empty or relative path never selects one.
func externalRuntimeQEMU(root string) (string, bool) {
	if root == "" || !filepath.IsAbs(root) {
		return "", false
	}
	qemu := filepath.Join(root, "bin", qemuExecutable)
	if info, err := os.Stat(qemu); err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return qemu, true
}
