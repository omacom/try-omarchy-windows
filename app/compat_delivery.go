package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const (
	compatOverlayArtifact = "compat-overlay.tar"
	kernelModulesArtifact = "kernel-modules.tar"
	compatAppliedFilename = "compat-applied.json"
	compatAppliedSchema   = 1
)

type guestCompatInfo struct {
	CompatRevision int    `json:"compatRevision"`
	KernelRelease  string `json:"kernelRelease"`
}

type compatAppliedState struct {
	Schema         int    `json:"schema"`
	DiskID         string `json:"diskID"`
	CompatRevision int    `json:"compatRevision"`
	KernelRelease  string `json:"kernelRelease"`
}

func readGuestCompatInfo(manifestPath string) (guestCompatInfo, error) {
	f, err := os.Open(manifestPath)
	if err != nil {
		return guestCompatInfo{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxGuestManifestBytes+1))
	if err != nil {
		return guestCompatInfo{}, err
	}
	if len(data) > maxGuestManifestBytes {
		return guestCompatInfo{}, fmt.Errorf("guest artifact manifest is too large")
	}
	var manifest struct {
		Guest guestCompatInfo `json:"guest"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return guestCompatInfo{}, fmt.Errorf("parsing guest artifact manifest: %w", err)
	}
	manifest.Guest.KernelRelease = strings.TrimSpace(manifest.Guest.KernelRelease)
	return manifest.Guest, nil
}

func readCompatApplied(vmDir, diskID string) compatAppliedState {
	if diskID == "" {
		return compatAppliedState{}
	}
	data, err := os.ReadFile(filepath.Join(vmDir, compatAppliedFilename))
	if err != nil || len(data) > maxPayloadUpdateStateBytes {
		return compatAppliedState{}
	}
	var state compatAppliedState
	if err := json.Unmarshal(data, &state); err != nil || state.Schema != compatAppliedSchema {
		return compatAppliedState{}
	}
	if state.DiskID != diskID {
		return compatAppliedState{}
	}
	return state
}

func writeCompatApplied(vmDir string, state compatAppliedState) error {
	state.Schema = compatAppliedSchema
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeUpdateFile(filepath.Join(vmDir, compatAppliedFilename), data)
}

func clearCompatApplied(vmDir string) {
	_ = removeUpdateFile(filepath.Join(vmDir, compatAppliedFilename))
}

func recordDiskCompatApplied(cfg *config) {
	if cfg == nil || cfg.disk == "" || cfg.guestDir == "" || cfg.vmDir == "" {
		return
	}
	info, err := readGuestCompatInfo(filepath.Join(cfg.guestDir, "guest-manifest.json"))
	if err != nil || info.CompatRevision <= 0 || info.KernelRelease == "" {
		return
	}
	id, err := diskIdentity(cfg.disk)
	if err != nil || id == "" {
		return
	}
	if err := writeCompatApplied(cfg.vmDir, compatAppliedState{
		DiskID:         id,
		CompatRevision: info.CompatRevision,
		KernelRelease:  info.KernelRelease,
	}); err != nil {
		logf("recording guest compatibility state: %v", err)
	}
}

func cleanupGuestCompatArchives(cfg *config) {
	if cfg == nil || cfg.guestDir == "" {
		return
	}
	info, err := readGuestCompatInfo(filepath.Join(cfg.guestDir, "guest-manifest.json"))
	if err != nil || info.CompatRevision <= 0 || info.KernelRelease == "" {
		return
	}
	id, err := diskIdentity(cfg.disk)
	if err != nil || id == "" {
		return
	}
	applied := readCompatApplied(cfg.vmDir, id)
	if applied.CompatRevision == info.CompatRevision && applied.KernelRelease == info.KernelRelease {
		// Keep compat-overlay.tar (~16 MB) in guest/ so guest.previous/ retains
		// it for offline rollbacks; remove the large kernel-modules.tar (~155 MB)
		// once applied because older kernel module trees remain on disk.
		_ = removeCachedFile(filepath.Join(cfg.guestDir, kernelModulesArtifact))
	}
}

// ensureRollbackCompatOverlay best-effort caches the currently active guest's
// compat-overlay.tar inside guest/ while online staging a newer update, so
// rolling back to this guest later works completely offline even on an
// installation that started from a fresh disk.
func ensureRollbackCompatOverlay(ctx context.Context, dir string, client *http.Client) {
	if dir == "" || client == nil {
		return
	}
	guestDir := filepath.Join(dir, "guest")
	release, digest, ok := installReceiptIdentity(guestDir)
	if !ok || release == "" || !validSHA256(digest) {
		return
	}
	sums, err := readPortableManifest(filepath.Join(guestDir, "SHA256SUMS"), digest)
	if err != nil {
		return
	}
	sum := normalizedSHA256(sums[compatOverlayArtifact])
	if !validSHA256(sum) {
		return
	}
	dest := filepath.Join(guestDir, compatOverlayArtifact)
	if match, err := verifyFileSHA256Context(ctx, dest, sum, nil); err == nil && match {
		return
	}
	opts := defaultDownloadOptions()
	opts.ctx = ctx
	if err := downloadVerifiedWithOptions(client, normalizedRelease(release)+"/"+compatOverlayArtifact, dest, sum, nil, opts); err != nil {
		logf("caching rollback compatibility overlay skipped: %v", err)
	}
}

// ensureGuestCompat prepares optional read-only upgrade archives for an
// existing disk whose compatibility revision or kernel release differs from
// the active guest payload. Fresh disks already match the active guest and
// normal boots attach no extra drives. Rollbacks never require network, and
// offline network failures fall back to booting so already-matching disks
// (snapshot restore, backup restore, moved folder) still boot offline while
// the guest refuses to commit a genuinely mismatched overlay.
func ensureGuestCompat(cfg *config, release, sumsSHA256 string, rolledBack bool) error {
	cfg.compatOverlayPath = ""
	cfg.kernelModulesPath = ""
	cfg.compatArchiveMissing = false
	info, err := readGuestCompatInfo(filepath.Join(cfg.guestDir, "guest-manifest.json"))
	if err != nil {
		if os.IsNotExist(err) {
			clearCompatApplied(cfg.vmDir)
			return nil
		}
		return err
	}
	if info.CompatRevision <= 0 || info.KernelRelease == "" {
		clearCompatApplied(cfg.vmDir)
		return nil
	}
	id, err := diskIdentity(cfg.disk)
	if err != nil {
		id = ""
	}
	var applied compatAppliedState
	if !rolledBack {
		applied = readCompatApplied(cfg.vmDir, id)
	}
	needCompat := rolledBack || applied.CompatRevision != info.CompatRevision || applied.KernelRelease != info.KernelRelease
	needKmods := rolledBack || applied.KernelRelease != info.KernelRelease
	if !needCompat && !needKmods {
		_ = removeCachedFile(filepath.Join(cfg.guestDir, kernelModulesArtifact))
		return nil
	}
	client := newDownloadClient()
	_, sums, err := resolveGuestManifest(cfg, client, release, sumsSHA256, !rolledBack)
	if err != nil {
		if rolledBack || factoryUnavailable(err) {
			cfg.compatArchiveMissing = true
			logf("guest compatibility: manifest unavailable offline (%v); booting to verify on-disk state", err)
			return nil
		}
		return fmt.Errorf("authenticating compatibility archives: %w", err)
	}
	ui := getUI()
	fetchArchive := func(name string) (string, error) {
		sum := normalizedSHA256(sums[name])
		if !validSHA256(sum) {
			return "", nil
		}
		dest := filepath.Join(cfg.guestDir, name)
		ok, err := verifyFileSHA256(dest, sum, nil)
		if err != nil {
			return "", err
		}
		if ok {
			return dest, nil
		}
		if cfg.payloadDir != "" {
			cached := filepath.Join(portablePayloadDirectory(cfg.payloadDir, sumsSHA256), name)
			ok, err := verifyFileSHA256(cached, sum, nil)
			if err != nil {
				return "", err
			}
			if ok {
				if err := ensureVerifiedPortableCopy(cached, dest, sum, uiTextWith("status.checking_cached_file", map[string]string{"file": name}), ui); err != nil {
					return "", err
				}
				return dest, nil
			}
		}
		if rolledBack {
			cfg.compatArchiveMissing = true
			logf("guest compatibility: rollback has no local %s; booting with on-disk state", name)
			return "", nil
		}
		status := uiText("status.preparing_image_update")
		if err := ensureVerifiedDownload(client, normalizedRelease(release)+"/"+name, dest, sum, status, ui); err != nil {
			if factoryUnavailable(err) {
				cfg.compatArchiveMissing = true
				logf("guest compatibility: %s unavailable offline (%v); booting to verify on-disk state", name, err)
				return "", nil
			}
			return "", err
		}
		return dest, nil
	}
	if needCompat {
		path, err := fetchArchive(compatOverlayArtifact)
		if err != nil {
			return fmt.Errorf("preparing %s: %w", compatOverlayArtifact, err)
		}
		cfg.compatOverlayPath = path
	}
	if needKmods {
		path, err := fetchArchive(kernelModulesArtifact)
		if err != nil {
			return fmt.Errorf("preparing %s: %w", kernelModulesArtifact, err)
		}
		cfg.kernelModulesPath = path
	}
	// Clear the previous confirmation before booting with upgrade archives so
	// a failed boot and rollback will always re-apply the restored guest's
	// compatibility state.
	if cfg.compatOverlayPath != "" || cfg.kernelModulesPath != "" {
		clearCompatApplied(cfg.vmDir)
		logf("guest compatibility: attaching upgrade archives (compat=%v, kmods=%v, target=%d:%s)",
			cfg.compatOverlayPath != "", cfg.kernelModulesPath != "", info.CompatRevision, info.KernelRelease)
	}
	return nil
}

// optionalUpgradeArtifacts returns any optional compatibility archives listed
// in sums that should be staged alongside an update for an installation whose
// current kernel release is installedKernel (empty if unknown).
func optionalUpgradeArtifacts(sums map[string]string, manifestPath, installedKernel string) []string {
	var extra []string
	if validSHA256(sums[compatOverlayArtifact]) {
		extra = append(extra, compatOverlayArtifact)
	}
	if validSHA256(sums[kernelModulesArtifact]) {
		info, err := readGuestCompatInfo(manifestPath)
		if err != nil || info.KernelRelease == "" || installedKernel == "" || info.KernelRelease != installedKernel {
			extra = append(extra, kernelModulesArtifact)
		}
	}
	return extra
}

func installedGuestKernelRelease(dir string) string {
	info, err := readGuestCompatInfo(filepath.Join(dir, "guest", "guest-manifest.json"))
	if err != nil {
		return ""
	}
	return info.KernelRelease
}
