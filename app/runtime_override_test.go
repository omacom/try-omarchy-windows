package main

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
)

func TestExternalRuntimeNeedsAnExplicitPath(t *testing.T) {
	cfg := &config{}
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	registerRuntimeOverride(flags, cfg)
	if err := flags.Parse(nil); err != nil {
		t.Fatal(err)
	}
	if cfg.winqEmu != "" {
		t.Fatalf("-winq defaults to %q; an unverified folder must never be picked up by default", cfg.winqEmu)
	}

	// A QEMU below the working directory must not be found through an empty
	// or relative path.
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "bin", qemuExecutable), []byte("planted"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	for _, root := range []string{"", ".", "bin"} {
		if qemu, ok := externalRuntimeQEMU(root); ok {
			t.Fatalf("externalRuntimeQEMU(%q) selected %s", root, qemu)
		}
	}

	if err := flags.Parse([]string{"-winq", work}); err != nil {
		t.Fatal(err)
	}
	qemu, ok := externalRuntimeQEMU(cfg.winqEmu)
	if !ok || qemu != filepath.Join(work, "bin", qemuExecutable) {
		t.Fatalf("explicit -winq was not used: %q %v", qemu, ok)
	}
	if _, ok := externalRuntimeQEMU(filepath.Join(work, "missing")); ok {
		t.Fatal("a folder without QEMU was selected")
	}
	if err := os.Remove(qemu); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(qemu, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := externalRuntimeQEMU(work); ok {
		t.Fatal("a directory named like QEMU was selected")
	}
}
