package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func TestDecompressInlineSHA256AndSparseBlocks(t *testing.T) {
	configureSetupCancellation(false)
	dir := t.TempDir()
	// Build a 3 MiB payload with non-zero and all-zero 64 KiB regions.
	raw := make([]byte, 3<<20)
	for i := range 64 << 10 {
		raw[i] = byte(i%251 + 1)
	}
	// Leave [64 KiB, 1 MiB) zero, put data at [1 MiB + 128 KiB, 1 MiB + 192 KiB),
	// and put a tail block at the very end.
	for i := (1 << 20) + (128 << 10); i < (1<<20)+(192<<10); i++ {
		raw[i] = byte((i * 7) % 253)
	}
	for i := len(raw) - 4096; i < len(raw); i++ {
		raw[i] = 0x5a
	}
	sumBytes := sha256.Sum256(raw)
	wantSum := hex.EncodeToString(sumBytes[:])

	zstPath := filepath.Join(dir, "rootfs.ext4.zst")
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	compressed := enc.EncodeAll(raw, nil)
	enc.Close()
	if err := os.WriteFile(zstPath, compressed, 0o644); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(dir, "rootfs.ext4")
	if err := decompress(zstPath, dest, wantSum, getUI()); err != nil {
		t.Fatalf("decompress valid image: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("decompressed bytes differ (got %d bytes, want %d)", len(got), len(raw))
	}

	// Bad checksum must fail and leave neither dest nor .part behind.
	badDest := filepath.Join(dir, "bad.ext4")
	badSum := strings.Repeat("0", 64)
	if err := decompress(zstPath, badDest, badSum, getUI()); err == nil {
		t.Fatal("expected checksum mismatch error")
	}
	for _, p := range []string{badDest, badDest + ".part"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be removed on mismatch", p)
		}
	}
}

func TestSparseCopyRangesPreservesExactBytes(t *testing.T) {
	configureSetupCancellation(false)
	dir := t.TempDir()
	raw := make([]byte, (2<<20)+(32<<10))
	for i := 0; i < 96<<10; i++ {
		raw[i] = byte(i%199 + 1)
	}
	for i := 1 << 20; i < (1<<20)+(128<<10); i++ {
		raw[i] = byte((i * 13) % 251)
	}
	raw[len(raw)-1] = 0xab

	srcPath := filepath.Join(dir, "src.raw")
	dstPath := filepath.Join(dir, "dst.raw")
	if err := os.WriteFile(srcPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := os.Open(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.Create(dstPath)
	if err != nil {
		t.Fatal(err)
	}
	ranges := []sparseRange{
		{offset: 0, length: 128 << 10},
		{offset: 1 << 20, length: 128 << 10},
		{offset: int64(len(raw)) - 4096, length: 4096},
	}
	if err := sparseCopyRanges(dst, src, int64(len(raw)), ranges, getUI()); err != nil {
		dst.Close()
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dstPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("copied bytes differ (got %d bytes, want %d)", len(got), len(raw))
	}
}

func TestExternalCompatDeliveryLifecycle(t *testing.T) {
	configureSetupCancellation(false)
	dir := t.TempDir()
	guestDir := filepath.Join(dir, "guest")
	vmDir := filepath.Join(dir, "vm")
	if err := os.MkdirAll(guestDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(vmDir, 0o755); err != nil {
		t.Fatal(err)
	}
	diskPath := filepath.Join(vmDir, "disk.raw")
	if err := os.WriteFile(diskPath, []byte("existing-disk"), 0o644); err != nil {
		t.Fatal(err)
	}

	compatBytes := []byte("compat-overlay-tar-bytes")
	kmodsBytes := []byte("kernel-modules-tar-bytes")
	compatSum := testSHA256(compatBytes)
	kmodsSum := testSHA256(kmodsBytes)

	writeManifest := func(rev int, kernel string) string {
		manifest := map[string]any{
			"schemaVersion": 1,
			"guest": map[string]any{
				"architecture":   "x86_64",
				"profile":        "factory",
				"compatRevision": rev,
				"kernelRelease":  kernel,
			},
			"artifacts": []map[string]any{
				{"path": "rootfs.ext4", "bytes": 100, "sha256": testSHA256([]byte("rootfs"))},
				{"path": "rootfs.ext4.zst", "bytes": 50, "sha256": testSHA256([]byte("zst"))},
				{"path": compatOverlayArtifact, "bytes": len(compatBytes), "sha256": compatSum},
				{"path": kernelModulesArtifact, "bytes": len(kmodsBytes), "sha256": kmodsSum},
			},
		}
		data, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(guestDir, "guest-manifest.json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
		sumsText := strings.Join([]string{
			testSHA256([]byte("rootfs")) + "  rootfs.ext4",
			testSHA256([]byte("zst")) + "  rootfs.ext4.zst",
			compatSum + "  " + compatOverlayArtifact,
			kmodsSum + "  " + kernelModulesArtifact,
			testSHA256(data) + "  guest-manifest.json",
		}, "\n") + "\n"
		if err := os.WriteFile(filepath.Join(guestDir, "SHA256SUMS"), []byte(sumsText), 0o644); err != nil {
			t.Fatal(err)
		}
		return testSHA256([]byte(sumsText))
	}

	requested := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		requested = append(requested, name)
		switch name {
		case compatOverlayArtifact:
			_, _ = w.Write(compatBytes)
		case kernelModulesArtifact:
			_, _ = w.Write(kmodsBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	sumsDigest := writeManifest(87, "7.3.6-arch1-2")
	cfg := &config{
		dir:        dir,
		guestDir:   guestDir,
		vmDir:      vmDir,
		disk:       diskPath,
		diskFormat: "raw",
		memMiB:     4096,
		cpus:       4,
		audio:      "none",
	}

	// 1. Existing disk with no compat receipt needs both compat and kmods.
	if err := ensureGuestCompat(cfg, server.URL, sumsDigest, false); err != nil {
		t.Fatalf("upgrade ensureGuestCompat: %v", err)
	}
	if cfg.compatOverlayPath == "" || cfg.kernelModulesPath == "" {
		t.Fatalf("expected both archives attached, got compat=%q kmods=%q", cfg.compatOverlayPath, cfg.kernelModulesPath)
	}
	args := buildQemuArgs(cfg, "root=/dev/vda")
	if !slices.Contains(args, "id=compat0,file="+cfg.compatOverlayPath+",format=raw,readonly=on,if=none") ||
		!slices.Contains(args, "virtio-blk-pci,drive=compat0,serial=tryomarchy-compat,addr=0x1c") {
		t.Fatalf("missing compat drive in QEMU args: %v", args)
	}
	if !slices.Contains(args, "id=kmods0,file="+cfg.kernelModulesPath+",format=raw,readonly=on,if=none") ||
		!slices.Contains(args, "virtio-blk-pci,drive=kmods0,serial=tryomarchy-kmods,addr=0x1d") {
		t.Fatalf("missing kmods drive in QEMU args: %v", args)
	}

	// 2. Guest reports ready -> record receipt and clean up kernel-modules.tar
	// while retaining compat-overlay.tar (~16 MB) for offline rollbacks.
	recordDiskCompatApplied(cfg)
	cleanupGuestCompatArchives(cfg)
	if _, err := os.Stat(filepath.Join(guestDir, kernelModulesArtifact)); !os.IsNotExist(err) {
		t.Fatalf("expected %s cleaned up after ready", kernelModulesArtifact)
	}
	if _, err := os.Stat(filepath.Join(guestDir, compatOverlayArtifact)); err != nil {
		t.Fatalf("expected %s retained for offline rollback: %v", compatOverlayArtifact, err)
	}

	// 3. Warm boot on same rev + kernel attaches neither and makes no requests.
	requested = nil
	if err := ensureGuestCompat(cfg, server.URL, sumsDigest, false); err != nil {
		t.Fatalf("warm ensureGuestCompat: %v", err)
	}
	if cfg.compatOverlayPath != "" || cfg.kernelModulesPath != "" || len(requested) != 0 {
		t.Fatalf("warm boot should not fetch/attach compat: compat=%q kmods=%q req=%v", cfg.compatOverlayPath, cfg.kernelModulesPath, requested)
	}

	// 4. Offline rollback uses retained compat-overlay.tar with zero network calls.
	requested = nil
	if err := ensureGuestCompat(cfg, "http://127.0.0.1:1", sumsDigest, true); err != nil {
		t.Fatalf("offline rollback ensureGuestCompat: %v", err)
	}
	if cfg.compatOverlayPath != filepath.Join(guestDir, compatOverlayArtifact) || cfg.kernelModulesPath != "" || len(requested) != 0 {
		t.Fatalf("offline rollback = compat:%q kmods:%q req:%v", cfg.compatOverlayPath, cfg.kernelModulesPath, requested)
	}

	// Re-confirm applied state before testing same-kernel update.
	recordDiskCompatApplied(cfg)

	// 5. Same-kernel update (rev 87 -> 88, kernel unchanged) fetches ONLY compat-overlay.tar!
	// Remove retained rev-87 compat-overlay.tar first so we assert the network fetch.
	_ = os.Remove(filepath.Join(guestDir, compatOverlayArtifact))
	sumsDigest = writeManifest(88, "7.3.6-arch1-2")
	requested = nil
	if err := ensureGuestCompat(cfg, server.URL, sumsDigest, false); err != nil {
		t.Fatalf("same-kernel update ensureGuestCompat: %v", err)
	}
	if cfg.compatOverlayPath == "" || cfg.kernelModulesPath != "" {
		t.Fatalf("same-kernel update should attach only compat, got compat=%q kmods=%q", cfg.compatOverlayPath, cfg.kernelModulesPath)
	}
	if !slices.Equal(requested, []string{compatOverlayArtifact}) {
		t.Fatalf("same-kernel update requested unexpected files: %v", requested)
	}

	// 5b. Explicit older-revision pin on same kernel (rev 88 -> 87) still attaches compat-overlay.tar!
	recordDiskCompatApplied(cfg)
	_ = os.Remove(filepath.Join(guestDir, compatOverlayArtifact))
	sumsDigest = writeManifest(87, "7.3.6-arch1-2")
	requested = nil
	if err := ensureGuestCompat(cfg, server.URL, sumsDigest, false); err != nil {
		t.Fatalf("explicit downgrade ensureGuestCompat: %v", err)
	}
	if cfg.compatOverlayPath == "" || cfg.kernelModulesPath != "" || cfg.compatArchiveMissing {
		t.Fatalf("explicit downgrade should attach compat only: compat=%q kmods=%q missing=%v", cfg.compatOverlayPath, cfg.kernelModulesPath, cfg.compatArchiveMissing)
	}
	if !slices.Equal(requested, []string{compatOverlayArtifact}) {
		t.Fatalf("explicit downgrade requested unexpected files: %v", requested)
	}
	sumsDigest = writeManifest(88, "7.3.6-arch1-2")

	// 6. Offline fallback (moved folder / snapshot restore with unreachable server)
	// does not hard-fail before QEMU, and flags compatArchiveMissing so confirmation
	// is deferred until the missing archive is actually applied.
	_ = os.Remove(filepath.Join(guestDir, compatOverlayArtifact))
	_ = os.Remove(filepath.Join(guestDir, kernelModulesArtifact))
	clearCompatApplied(vmDir)
	if err := ensureGuestCompat(cfg, "http://127.0.0.1:1", sumsDigest, false); err != nil {
		t.Fatalf("offline fallback ensureGuestCompat should not hard-fail: %v", err)
	}
	if cfg.compatOverlayPath != "" || cfg.kernelModulesPath != "" || !cfg.compatArchiveMissing {
		t.Fatalf("offline fallback = compat:%q kmods:%q missing:%v", cfg.compatOverlayPath, cfg.kernelModulesPath, cfg.compatArchiveMissing)
	}

	// 7. Pre-0.18 guest manifest (no compatRevision) clears stale compat-applied.json.
	recordDiskCompatApplied(cfg)
	if _, err := os.Stat(filepath.Join(vmDir, compatAppliedFilename)); err != nil {
		t.Fatalf("expected compat-applied.json before pre-0.18 switch: %v", err)
	}
	oldManifest := `{"schemaVersion":1,"guest":{"architecture":"x86_64"},"artifacts":[]}`
	if err := os.WriteFile(filepath.Join(guestDir, "guest-manifest.json"), []byte(oldManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureGuestCompat(cfg, server.URL, sumsDigest, false); err != nil {
		t.Fatalf("pre-0.18 ensureGuestCompat: %v", err)
	}
	if _, err := os.Stat(filepath.Join(vmDir, compatAppliedFilename)); !os.IsNotExist(err) {
		t.Fatalf("expected stale compat-applied.json cleared on pre-0.18 manifest")
	}

	// 8. optionalUpgradeArtifacts skips kernel-modules.tar when kernel matches.
	sums := map[string]string{
		compatOverlayArtifact: compatSum,
		kernelModulesArtifact: kmodsSum,
	}
	writeManifest(88, "7.3.6-arch1-2")
	gotSame := optionalUpgradeArtifacts(sums, filepath.Join(guestDir, "guest-manifest.json"), "7.3.6-arch1-2")
	if !slices.Equal(gotSame, []string{compatOverlayArtifact}) {
		t.Fatalf("same kernel optional artifacts = %v, want [%s]", gotSame, compatOverlayArtifact)
	}
	gotDiff := optionalUpgradeArtifacts(sums, filepath.Join(guestDir, "guest-manifest.json"), "7.2.15-arch1-1")
	if !slices.Equal(gotDiff, []string{compatOverlayArtifact, kernelModulesArtifact}) {
		t.Fatalf("different kernel optional artifacts = %v, want both", gotDiff)
	}
}

func TestFolderUpdateRequiresCompatArchivesWhenListed(t *testing.T) {
	configureSetupCancellation(false)
	files := updatePayloadFixture()
	compatData := []byte("folder-compat-overlay")
	kmodsData := []byte("folder-kernel-modules")
	files[compatOverlayArtifact] = compatData
	files[kernelModulesArtifact] = kmodsData
	files["SHA256SUMS"] = append(
		append([]byte(nil), files["SHA256SUMS"]...),
		[]byte(testSHA256(compatData)+"  "+compatOverlayArtifact+"\n"+testSHA256(kmodsData)+"  "+kernelModulesArtifact+"\n")...,
	)
	digest := testSHA256(files["SHA256SUMS"])
	pins := pinnedPayloadUpdate{"https://example.test/release", digest, "https://example.test/release", digest}

	// Missing compat-overlay.tar must be rejected before staging.
	missingFolder, dir1 := t.TempDir(), t.TempDir()
	for name, data := range files {
		if name == compatOverlayArtifact {
			continue
		}
		if err := os.WriteFile(filepath.Join(missingFolder, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := stagePinnedPayloadFolder(context.Background(), missingFolder, dir1, updatePayloadRoot(dir1, "", false), pins); err == nil {
		t.Fatal("expected folder missing compat-overlay.tar to be rejected")
	}

	// Complete folder copies and verifies both compat archives into payload cache.
	fullFolder, dir2 := t.TempDir(), t.TempDir()
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(fullFolder, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root2 := updatePayloadRoot(dir2, "", false)
	if err := stagePinnedPayloadFolder(context.Background(), fullFolder, dir2, root2, pins); err != nil {
		t.Fatalf("complete folder import failed: %v", err)
	}
	for _, extra := range []string{compatOverlayArtifact, kernelModulesArtifact} {
		if _, err := os.Stat(filepath.Join(root2, digest, extra)); err != nil {
			t.Fatalf("expected %s staged in payload cache: %v", extra, err)
		}
	}
}

func TestInlineDownloadAcceptsUppercaseSHA256(t *testing.T) {
	configureSetupCancellation(false)
	payload := []byte("uppercase-sha256-test-payload")
	upperSum := strings.ToUpper(testSHA256(payload))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	dest := filepath.Join(t.TempDir(), "artifact.bin")
	_, _, err := downloadAttemptContext(context.Background(), server.Client(), server.URL, dest, upperSum, nil, defaultDownloadOptions().idleTimeout)
	if err != nil {
		t.Fatalf("downloadAttemptContext with uppercase SHA256 failed: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("unexpected downloaded content: err=%v len=%d", err, len(got))
	}
}
