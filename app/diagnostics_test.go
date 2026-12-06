package main

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteDiagnosticsBundlesLogsStateAndFactsOnly(t *testing.T) {
	dir := t.TempDir()
	write := func(relative, content string) {
		p := filepath.Join(dir, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("vm/shell.log", "12:00:00 booting "+strings.ToUpper(dir)+" tryomarchy.sshkey=AAA-user-at-pc\n")
	write("vm/qemu-stderr.log", "WHPX: Failed to enable nested virtualization, hr=80370302\n")
	write("settings.json", `{"schemaVersion":1,"share":"C:\\Users\\secret\\Work","forwards":["tcp:2222:22"],"sshKey":"C:\\Users\\secret\\.ssh\\id.pub"}`)
	write(desktopPreferencesFilename, `{"schemaVersion":1,"cameraID":"private-camera-serial","cameraDisabled":true,"volumeSyncDisabled":true}`)
	write(audioPreferencesFilename, `{"schemaVersion":1,"output":"private-person-headphones"}`)
	write(audioEndpointsFilename, `{"schemaVersion":1,"outputId":"private-endpoint-id"}`)
	write("guest/install-state.json", `{"version":1}`)
	write("runtime/runtime-install-state.json", `{"version":1}`)
	write("guest/guest-manifest.json", `{"kind":"try-omarchy-guest-artifacts"}`)
	write("vm/disk.raw", strings.Repeat("x", 4096))
	write("guest/rootfs.ext4", "not a log")
	big := bytes.Repeat([]byte("old line\n"), diagnosticTailBytes/9+2000)
	copy(big[len(big)-9:], []byte("NEWEST!!\n"))
	write("vm/serial.log", string(big))

	path, err := writeDiagnostics(dir, map[string]string{"launcher.version": "v9.9.9", "host.os": "test"})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != filepath.Join(dir, "diagnostics") || !strings.HasPrefix(filepath.Base(path), "try-omarchy-diagnostics-") {
		t.Fatalf("bundle path %s", path)
	}
	if _, err := os.Stat(path + ".part"); !os.IsNotExist(err) {
		t.Fatal("staging file left behind")
	}

	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	contents := map[string]string{}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(rc)
		rc.Close()
		contents[f.Name] = string(data)
	}
	for _, want := range []string{"facts.txt", "contents.txt", "vm/shell.log", "vm/qemu-stderr.log", "settings.redacted.json", "guest/install-state.json", "runtime/runtime-install-state.json", "guest/guest-manifest.json", "vm/serial.log"} {
		if _, ok := contents[want]; !ok {
			t.Fatalf("bundle lacks %s; has %v", want, keys(contents))
		}
	}
	for _, forbidden := range []string{"vm/disk.raw", "guest/rootfs.ext4", audioPreferencesFilename, audioEndpointsFilename} {
		if _, ok := contents[forbidden]; ok {
			t.Fatalf("bundle includes %s", forbidden)
		}
	}
	if !strings.Contains(contents["facts.txt"], "host.os: test\n") || !strings.Contains(contents["facts.txt"], "launcher.version: v9.9.9\n") {
		t.Fatalf("facts.txt = %q", contents["facts.txt"])
	}
	if strings.Contains(contents["settings.redacted.json"], `C:\\Users`) ||
		!strings.Contains(contents["settings.redacted.json"], `"shareConfigured": true`) ||
		!strings.Contains(contents["settings.redacted.json"], `"sshKeyConfigured": true`) {
		t.Fatalf("settings were not safely summarized: %s", contents["settings.redacted.json"])
	}
	if strings.Contains(strings.ToLower(contents["vm/shell.log"]), strings.ToLower(dir)) || strings.Contains(contents["vm/shell.log"], "AAA-user-at-pc") {
		t.Fatalf("sensitive diagnostic values were not redacted: %s", contents["vm/shell.log"])
	}
	if data := contents["desktop-preferences.redacted.json"]; strings.Contains(data, "private-camera-serial") || !strings.Contains(data, `"cameraSelected": true`) || !strings.Contains(data, `"cameraDisabled": true`) || !strings.Contains(data, `"volumeSyncDisabled": true`) {
		t.Fatalf("device preferences were not safely summarized: %s", data)
	}
	if data := contents["audio-preferences.redacted.json"]; strings.Contains(data, "private-person") || !strings.Contains(data, `"outputSelected": true`) || !strings.Contains(data, `"inputSelected": false`) {
		t.Fatalf("audio preferences were not safely summarized: %s", data)
	}
	serial := contents["vm/serial.log"]
	if !strings.HasPrefix(serial, "[truncated: last") || !strings.HasSuffix(serial, "NEWEST!!\n") || len(serial) > diagnosticTailBytes+200 {
		t.Fatalf("large log not tailed: len=%d head=%q", len(serial), serial[:40])
	}
	if !strings.Contains(contents["contents.txt"], "vm/qemu-stderr.log\n") {
		t.Fatalf("contents.txt = %q", contents["contents.txt"])
	}
}

func TestDiagnosticsRedactPersonalDetailsOutsideKnownFolders(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("USERNAME", "Ana")
	t.Setenv("COMPUTERNAME", "ANA-LAPTOP")
	t.Setenv("USERDOMAIN", "WORKGROUP")
	if err := os.WriteFile(settingsPath(dir), []byte(`{"schemaVersion":1,"share":"D:\\Clients\\Acme Plans","sshKey":"E:\\keys\\ana.pub"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	log := strings.Join([]string{
		`shared folder: D:\Clients\Acme Plans contains links: d:/clients/acme plans/x`,
		`ssh key E:\keys\ana.pub`,
		`settings at C:\Users\bob\AppData and "C:\\Users\\carol\\x"`,
		`audio: Ana's AirPods on ANA-LAPTOP for user ana`,
		`banana analysis stays, as does the user account and the workgroup`,
		`forwards: tcp:192.168.1.40:2222-:22, peer 100.101.102.103, router 10.1.1.1:53`,
		`guest 10.0.2.15 via 10.0.2.2, loopback 127.0.0.1, github 140.82.112.3:443`,
		`driver 11.11.58.136 and 31.0.21921.1000 and 10.0.26200`,
	}, "\n")
	got := redactDiagnosticText(log, diagnosticRedactions(dir))
	for _, private := range []string{"Clients", "clients", "Acme", "keys", "bob", "carol", "Ana", "ana's", "ANA-LAPTOP", "192.168.1.40", "100.101.102.103", "10.1.1.1"} {
		if strings.Contains(got, private) {
			t.Fatalf("%q was not redacted:\n%s", private, got)
		}
	}
	for _, kept := range []string{"banana analysis", "user account", "workgroup", "C:\\Users\\<redacted>\\AppData", `C:\\Users\\<redacted>\\x`, "10.0.2.15", "10.0.2.2", "127.0.0.1", "140.82.112.3", "11.11.58.136", "31.0.21921.1000", "10.0.26200"} {
		if !strings.Contains(got, kept) {
			t.Fatalf("%q was lost:\n%s", kept, got)
		}
	}
}

func TestWriteDiagnosticsWithNothingToCollectStillWritesFacts(t *testing.T) {
	dir := t.TempDir()
	facts := launcherFacts(&config{dir: dir, winqEmu: `C:\WINQ-EMU`, noGpu: true})
	if facts["launcher.noGpu"] != "true" {
		t.Fatalf("diagnostic configuration facts = %#v", facts)
	}
	for _, private := range []string{"launcher.winqPath", "launcher.dataDir", "launcher.args", "host.computer", "host.localAppData"} {
		if _, present := facts[private]; present {
			t.Fatalf("diagnostics included private fact %s: %#v", private, facts)
		}
	}
	if _, misleading := facts["launcher.gpu"]; misleading {
		t.Fatalf("diagnostics claimed a selected launch mode before launch: %#v", facts)
	}
	path, err := writeDiagnostics(dir, facts)
	if err != nil {
		t.Fatal(err)
	}
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if len(r.File) != 2 {
		t.Fatalf("expected facts and contents only, got %d entries", len(r.File))
	}
}

func TestDiagnosticRedactionASCIIAndUnicodeEdgeCases(t *testing.T) {
	redactor := diagnosticRedactor{
		paths: []string{`C:\Users\Alice\Work`, `/home/café/docs`, `Éclair/notes`, ""},
		names: []string{"alice", "José", "Émile", "bob_1", ""},
	}
	asciiIn := `opened C:\users\ALICE\work\a.txt and c:\USERS\alice\WORK\b.txt for Alice, malice, alice_2, bob_1, bob_10, (bob_1)`
	gotASCII := redactDiagnosticText(asciiIn, redactor)
	wantASCII := `opened <redacted-path>\a.txt and <redacted-path>\b.txt for <redacted-name>, malice, alice_2, <redacted-name>, bob_10, (<redacted-name>)`
	if gotASCII != wantASCII {
		t.Fatalf("ASCII redaction:\n got: %s\nwant: %s", gotASCII, wantASCII)
	}

	unicodeIn := `file /home/CAFÉ/docs/x and éclair/NOTES/y by josé, Joséphine, éMILE and ALICE`
	gotUnicode := redactDiagnosticText(unicodeIn, redactor)
	wantUnicode := `file <redacted-path>/x and <redacted-path>/y by <redacted-name>, Joséphine, <redacted-name> and <redacted-name>`
	if gotUnicode != wantUnicode {
		t.Fatalf("Unicode redaction:\n got: %s\nwant: %s", gotUnicode, wantUnicode)
	}

	// Non-ASCII text folding to ASCII (Kelvin sign U+212A folds to 'k' under (?i)).
	kelvinIn := "opened \u212Aen/docs/a.txt for \u212Aen"
	if got := redactDiagnosticText(kelvinIn, diagnosticRedactor{paths: []string{"ken/docs"}, names: []string{"ken"}}); got != "opened <redacted-path>/a.txt for <redacted-name>" {
		t.Fatalf("Unicode case-fold redaction: got %q", got)
	}

	// Needle longer than text and empty text must return unchanged without panicking.
	if got := redactDiagnosticText("hi", redactor); got != "hi" {
		t.Fatalf("short text redaction: got %q", got)
	}
	if got := redactDiagnosticText("", redactor); got != "" {
		t.Fatalf("empty text redaction: got %q", got)
	}

	// Overlapping ASCII word boundaries where first candidate is inside a longer word.
	wordIn := `banana ana-laptop ana`
	gotWord := redactDiagnosticText(wordIn, diagnosticRedactor{names: []string{"ana"}})
	wantWord := `banana <redacted-name>-laptop <redacted-name>`
	if gotWord != wantWord {
		t.Fatalf("word boundary redaction:\n got: %s\nwant: %s", gotWord, wantWord)
	}

	// Adversarial repeated characters with rejected word boundaries must stay linear.
	repeated := strings.Repeat("a", 512*1024) + " Alice aaa"
	gotRepeated := redactDiagnosticText(repeated, diagnosticRedactor{names: []string{"Alice", "aaa"}})
	wantSuffix := " <redacted-name> <redacted-name>"
	if !strings.HasSuffix(gotRepeated, wantSuffix) || len(gotRepeated) != 512*1024+len(wantSuffix) {
		t.Fatalf("repeated-char redaction failed: len=%d", len(gotRepeated))
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
