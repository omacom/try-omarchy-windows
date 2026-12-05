package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const endSessionBudget = 10 * time.Second
const guestExitFilename = "guest-exit.json"

// Reasons recorded with clean=false that are not an interrupted session.
const (
	// QEMU has been launched but is not under supervision yet. A launch that
	// ends here (startup failure, Cancel in the first seconds) never ran the
	// user's session.
	guestExitStarting = "starting"
	// The user cancelled startup and the guest was stopped before it was up.
	guestExitCancelled = "startup-cancelled"
	// The guest is up and supervised; this stays on disk if it never reports
	// a shutdown.
	guestExitRunning = "running"
)

type guestExitRecord struct {
	Clean  bool      `json:"clean"`
	Reason string    `json:"reason"`
	At     time.Time `json:"at"`
	RunID  string    `json:"runId,omitempty"`
}

var guestExitMu sync.Mutex

func recordGuestExit(dir string, clean bool, reason string) error {
	return writeGuestExit(dir, guestExitRecord{Clean: clean, Reason: reason})
}

func writeGuestExit(dir string, record guestExitRecord) error {
	guestExitMu.Lock()
	defer guestExitMu.Unlock()
	record.At = time.Now()
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, guestExitFilename)
	f, err := os.OpenFile(path+".part", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(append(data, '\n')); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(path+".part", path)
}

func cleanGuestShutdown(line string) bool {
	var event struct {
		Event string `json:"event"`
		Data  struct {
			Guest  bool   `json:"guest"`
			Reason string `json:"reason"`
		} `json:"data"`
	}
	return json.Unmarshal([]byte(line), &event) == nil && event.Event == "SHUTDOWN" && event.Data.Guest &&
		(event.Data.Reason == "guest-shutdown" || event.Data.Reason == "guest-reset")
}

func readGuestExit(dir string) (guestExitRecord, error) {
	var record guestExitRecord
	data, err := os.ReadFile(filepath.Join(dir, guestExitFilename))
	if err != nil {
		return record, err
	}
	err = json.Unmarshal(data, &record)
	return record, err
}

func previousGuestExitUnclean(dir string) (bool, error) {
	record, err := readGuestExit(dir)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if record.Reason == guestExitStarting || record.Reason == guestExitCancelled {
		return false, nil
	}
	return !record.Clean, nil
}

// offerSnapshotRecovery reports whether the next launch should ask about the
// snapshot tools: the last session was cut short and there is a snapshot to
// go back to. Without one the question leads to an empty window.
func offerSnapshotRecovery(dir string) (bool, error) {
	unclean, err := previousGuestExitUnclean(dir)
	if err != nil || !unclean {
		return false, err
	}
	snapshots, err := (checkpointStore{dir}).List()
	if err != nil {
		return false, err
	}
	return len(snapshots) > 0, nil
}

// powerdownGuest asks the guest to shut down via ACPI, continuing it first if
// its CPUs are stopped (host sleep pause or a werror=stop disk pause), since
// stopped CPUs cannot process the power button.
func powerdownGuest(call func(command string, result any) error) error {
	var state vmRuntimeStatus
	if err := call("query-status", &state); err != nil {
		return err
	}
	if state.Status == "paused" || state.Status == "io-error" {
		if err := call("cont", nil); err != nil {
			return err
		}
	}
	return call("system_powerdown", nil)
}

// The same deadline covers negotiation, poweroff and confirmation. A command
// acknowledgement is not proof of a clean exit; wait for the supervisor's
// recorded SHUTDOWN and process exit. Never spend a fresh budget per poll.
func endGuestSession(ctx context.Context, request func(context.Context) error, clean func() bool) bool {
	if clean() {
		return true
	}
	if request(ctx) != nil {
		return clean()
	}
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		if clean() {
			return true
		}
		select {
		case <-ctx.Done():
			return clean()
		case <-ticker.C:
		}
	}
}
