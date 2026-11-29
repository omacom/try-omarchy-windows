package main

import (
	"os"
	"path/filepath"
	"testing"
)

// pendingUpdateFixture is an installation on its first launch after an
// update: new payloads published, the previous ones kept, and both state
// files saying the update has started.
func pendingUpdateFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, kind := range []string{"guest", "runtime"} {
		writeVersionFile(t, filepath.Join(root, kind), "new")
		writeVersionFile(t, filepath.Join(root, kind+".previous"), "old")
	}
	if err := writePayloadUpdateState(root, &payloadUpdateState{
		Schema: payloadUpdateStateVersion, Version: "v0.17.0",
		GuestPending: true, RuntimePending: true, Started: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := writeLauncherUpdateState(root, &launcherUpdateState{
		Schema: updateStateVersion, Version: "v0.17.0", SHA256: testSHA256([]byte("launcher")),
		Started: true, HasPrevious: true,
	}); err != nil {
		t.Fatal(err)
	}
	return root
}

// nextLaunch is what the start of the following launch does with a pending
// payload update. It reports whether the update was rolled back.
func nextLaunch(t *testing.T, root string) bool {
	t.Helper()
	rolledBack, err := rollbackPendingPayloadUpdates(root)
	if err != nil {
		t.Fatal(err)
	}
	return rolledBack
}

func launcherWouldRollBack(t *testing.T, root string) bool {
	t.Helper()
	state, err := readLauncherUpdateState(root)
	if err != nil || state == nil {
		t.Fatalf("launcher update state: %v %v", state, err)
	}
	// The condition recoverLauncherUpdate rolls back on.
	return state.Started && !state.Interrupted
}

func TestExitBeforeBootDoesNotRollBackOrBlacklistAnUpdate(t *testing.T) {
	root := pendingUpdateFixture(t)
	// The user answered No to a question, or setup stopped with a message,
	// before QEMU was ever started.
	if err := excuseEarlyExit(root, false); err != nil {
		t.Fatal(err)
	}
	if launcherWouldRollBack(t, root) {
		t.Fatal("the launcher update would be rolled back without a boot attempt")
	}
	if nextLaunch(t, root) {
		t.Fatal("the payload update was rolled back without a boot attempt")
	}
	for _, kind := range []string{"guest", "runtime"} {
		if got := readVersionFile(t, filepath.Join(root, kind)); got != "new" {
			t.Fatalf("%s = %q; the update was discarded", kind, got)
		}
	}
	if failed := failedUpdateVersionFor(root, "v0.16.0"); failed != "" {
		t.Fatalf("%s was blacklisted without a boot attempt", failed)
	}
	// The retried launch is armed again: a crash now is a real failure.
	state, err := readPayloadUpdateState(root)
	if err != nil || state == nil || !state.Started || state.Interrupted {
		t.Fatalf("retried update is not armed: %+v %v", state, err)
	}
	if !nextLaunch(t, root) {
		t.Fatal("a launch that died after the retry did not roll back")
	}
	if failed := failedUpdateVersionFor(root, "v0.16.0"); failed != "v0.17.0" {
		t.Fatalf("failed update recorded as %q", failed)
	}
}

func TestUserChosenExitsAreExcusedEveryTime(t *testing.T) {
	root := pendingUpdateFixture(t)
	for attempt := 1; attempt <= maxExcusedEarlyExits+3; attempt++ {
		if err := excuseEarlyExit(root, false); err != nil {
			t.Fatal(err)
		}
		if nextLaunch(t, root) {
			t.Fatalf("declining a question %d time(s) rolled the update back", attempt)
		}
	}
	state, _ := readPayloadUpdateState(root)
	if state.EarlyExits != 0 {
		t.Fatalf("user choices were counted as failures: %d", state.EarlyExits)
	}
}

// A new launcher that can never get as far as starting QEMU fails the same
// way on every start. It must still be rolled back.
func TestRepeatedFailuresBeforeBootStillRollBack(t *testing.T) {
	root := pendingUpdateFixture(t)
	for attempt := 1; attempt <= maxExcusedEarlyExits; attempt++ {
		if err := excuseEarlyExit(root, true); err != nil {
			t.Fatal(err)
		}
		if launcherWouldRollBack(t, root) {
			t.Fatalf("launcher rolled back after %d failure(s) before boot", attempt)
		}
		if nextLaunch(t, root) {
			t.Fatalf("payloads rolled back after %d failure(s) before boot", attempt)
		}
		// recoverLauncherUpdate arms the launcher state the same way.
		launcher, _ := readLauncherUpdateState(root)
		launcher.Started, launcher.Interrupted = true, false
		if err := writeLauncherUpdateState(root, launcher); err != nil {
			t.Fatal(err)
		}
	}
	if err := excuseEarlyExit(root, true); err != nil {
		t.Fatal(err)
	}
	if !launcherWouldRollBack(t, root) {
		t.Fatal("a launcher that keeps failing before boot is never rolled back")
	}
	if !nextLaunch(t, root) {
		t.Fatal("payloads that keep failing before boot are never rolled back")
	}
	for _, kind := range []string{"guest", "runtime"} {
		if got := readVersionFile(t, filepath.Join(root, kind)); got != "old" {
			t.Fatalf("%s = %q after rollback", kind, got)
		}
	}
}

func TestExcuseEarlyExitWithoutAPendingUpdate(t *testing.T) {
	root := t.TempDir()
	if err := excuseEarlyExit(root, true); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("state was invented for an installation with no update: %v %v", entries, err)
	}
}

func TestFailedUpdateRecordExpiresOnANewerRelease(t *testing.T) {
	root := t.TempDir()
	recordFailedUpdate(root, "v0.17.0")
	marker := filepath.Join(launcherUpdateDir(root), failedUpdateFilename)

	// The launcher that rolled back, and a reinstall of the failed release,
	// still refuse it.
	for _, running := range []string{"v0.16.0", "v0.17.0"} {
		if got := failedUpdateVersionFor(root, running); got != "v0.17.0" {
			t.Fatalf("running %s: failed update = %q", running, got)
		}
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("the record was removed too early: %v", err)
	}

	// A newer release is running: the old failure no longer applies.
	if got := failedUpdateVersionFor(root, "v0.18.0"); got != "" {
		t.Fatalf("running a newer release: failed update = %q", got)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("an outdated record was kept: %v", err)
	}
	if got := failedUpdateVersionFor(root, "v0.16.0"); got != "" {
		t.Fatalf("a cleared record came back: %q", got)
	}
}

// A state file that cannot be read must be reported, not treated as "no
// update pending", and must not stop at a half-written excuse.
func TestExcuseEarlyExitReportsUnreadableState(t *testing.T) {
	root := pendingUpdateFixture(t)
	if err := os.WriteFile(filepath.Join(root, updateStateFilename), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := excuseEarlyExit(root, false); err == nil {
		t.Fatal("a damaged launcher update state was ignored")
	}
	payload, err := readPayloadUpdateState(root)
	if err != nil || payload == nil || payload.Interrupted {
		t.Fatalf("payload state changed although the launcher state was unreadable: %+v %v", payload, err)
	}

	root = pendingUpdateFixture(t)
	if err := os.WriteFile(filepath.Join(root, payloadUpdateStateFilename), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := excuseEarlyExit(root, false); err == nil {
		t.Fatal("a damaged payload update state was ignored")
	}
}

// Only one of the two state files may exist: a launcher-only update, or new
// payloads for the installed launcher.
func TestExcuseEarlyExitHandlesEitherStateAlone(t *testing.T) {
	root := pendingUpdateFixture(t)
	if err := os.Remove(filepath.Join(root, updateStateFilename)); err != nil {
		t.Fatal(err)
	}
	if err := excuseEarlyExit(root, true); err != nil {
		t.Fatal(err)
	}
	payload, _ := readPayloadUpdateState(root)
	if !payload.Interrupted || payload.EarlyExits != 1 {
		t.Fatalf("payload-only update not excused: %+v", payload)
	}
	if _, err := os.Stat(filepath.Join(root, updateStateFilename)); !os.IsNotExist(err) {
		t.Fatal("a launcher update state was invented")
	}

	root = pendingUpdateFixture(t)
	if err := os.Remove(filepath.Join(root, payloadUpdateStateFilename)); err != nil {
		t.Fatal(err)
	}
	if err := excuseEarlyExit(root, true); err != nil {
		t.Fatal(err)
	}
	launcher, _ := readLauncherUpdateState(root)
	if !launcher.Interrupted || launcher.EarlyExits != 1 {
		t.Fatalf("launcher-only update not excused: %+v", launcher)
	}
	if _, err := os.Stat(filepath.Join(root, payloadUpdateStateFilename)); !os.IsNotExist(err) {
		t.Fatal("a payload update state was invented")
	}
}

// The excuse is only real once it is on disk. If the launcher state cannot
// be written the caller must hear about it and the payload state stays as is.
func TestExcuseEarlyExitReportsAStateItCannotWrite(t *testing.T) {
	root := pendingUpdateFixture(t)
	// The state is written through this temporary name; a folder there
	// makes the write fail on every platform.
	if err := os.Mkdir(filepath.Join(root, updateStateFilename+".part"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := excuseEarlyExit(root, false); err == nil {
		t.Fatal("a launcher state that could not be written was reported as excused")
	}
	payload, err := readPayloadUpdateState(root)
	if err != nil || payload == nil || payload.Interrupted {
		t.Fatalf("payload state changed after the launcher state failed: %+v %v", payload, err)
	}
}
