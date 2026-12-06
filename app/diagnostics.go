package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Diagnostics bundle for issue reports: the launcher and QEMU logs, the
// guest's serial output, settings, install and update state, and the
// authenticated manifest, plus a facts file about the machine. No disk
// images, no payloads, nothing outside the data directory. Paths inside the
// bundle mirror the data directory so a reader knows where each file lived.
var diagnosticFiles = []string{
	storageSettingsFilename,
	resourcePreferencesFilename,
	keyboardPreferencesFilename,
	"guest/" + installReceiptFilename,
	"runtime/" + runtimeReceiptFilename,
	updateStateFilename,
	payloadUpdateStateFilename,
	renderProbeFilename,
	gpuFreezeFilename,
	gpuLaunchFilename,
	"vm/shell.log",
	"vm/qemu-stderr.log",
	"vm/qemu.log",
	"vm/serial.log",
	"vm/serial-gpu.log",
	"guest/guest-manifest.json",
	"guest/build-spec.json",
}

// diagnosticTailBytes caps each log so a bundle stays mailable even after
// weeks of appended shell.log. The newest part is the useful part.
const diagnosticTailBytes = 2 * 1024 * 1024

// writeDiagnostics creates the bundle under dir/diagnostics and returns its
// path. Facts are written first in deterministic key order.
func writeDiagnostics(dir string, facts map[string]string) (string, error) {
	outDir := filepath.Join(dir, "diagnostics")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("try-omarchy-diagnostics-%s.zip", time.Now().Format("20060102-150405.000000000"))
	path := filepath.Join(outDir, name)
	tmp := path + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	w := zip.NewWriter(f)
	fail := func(err error) (string, error) {
		w.Close()
		f.Close()
		os.Remove(tmp)
		return "", err
	}

	keys := make([]string, 0, len(facts))
	for k := range facts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&sb, "%s: %s\n", k, facts[k])
	}
	if err := addDiagnosticText(w, "facts.txt", redactDiagnosticText(sb.String(), diagnosticRedactions(dir))); err != nil {
		return fail(err)
	}
	var included []string
	if settingsText, ok := sanitizedDiagnosticSettings(dir); ok {
		if err := addDiagnosticText(w, "settings.redacted.json", settingsText); err != nil {
			return fail(err)
		}
		included = append(included, "settings.redacted.json")
	}

	if info, err := os.Lstat(filepath.Join(dir, desktopPreferencesFilename)); err == nil && info.Mode().IsRegular() {
		if prefs, err := loadDesktopPreferences(dir); err == nil {
			// Device identity can contain a USB serial number; keep only selection state.
			value := map[string]any{"cameraDisabled": prefs.CameraDisabled, "microphoneDisabled": prefs.MicrophoneDisabled, "cameraSelected": prefs.CameraID != "", "automaticUpdatesDisabled": prefs.AutomaticUpdatesDisabled, "volumeSyncDisabled": prefs.VolumeSyncDisabled}
			data, _ := json.MarshalIndent(value, "", "  ")
			if err := addDiagnosticText(w, "desktop-preferences.redacted.json", string(data)); err != nil {
				return fail(err)
			}
			included = append(included, "desktop-preferences.redacted.json")
		}
	}
	if info, err := os.Lstat(filepath.Join(dir, launchPreferencesFilename)); err == nil && info.Mode().IsRegular() {
		if prefs, err := loadLaunchPreferences(dir); err == nil {
			data, _ := json.MarshalIndent(map[string]bool{"startAutomatically": prefs.StartAutomatically, "launchAtSignIn": prefs.LaunchAtSignIn}, "", "  ")
			if err := addDiagnosticText(w, launchPreferencesFilename, string(data)); err != nil {
				return fail(err)
			}
			included = append(included, launchPreferencesFilename)
		}
	}
	if info, err := os.Lstat(filepath.Join(dir, audioPreferencesFilename)); err == nil && info.Mode().IsRegular() {
		if prefs, err := loadAudioPreferences(dir); err == nil {
			// Friendly device names can contain a user's name. Report choices,
			// not identities, just as we do for cameras.
			value := map[string]bool{"outputSelected": prefs.Output != "", "inputSelected": prefs.Input != ""}
			data, _ := json.MarshalIndent(value, "", "  ")
			if err := addDiagnosticText(w, "audio-preferences.redacted.json", string(data)); err != nil {
				return fail(err)
			}
			included = append(included, "audio-preferences.redacted.json")
		}
	}
	redactions := diagnosticRedactions(dir)
	for _, relative := range diagnosticFiles {
		source := filepath.Join(dir, filepath.FromSlash(relative))
		info, err := os.Lstat(source)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if err := addDiagnosticFile(w, relative, source, info, redactions); err != nil {
			return fail(fmt.Errorf("%s: %w", relative, err))
		}
		included = append(included, relative)
	}
	if err := addDiagnosticText(w, "contents.txt", strings.Join(included, "\n")+"\n"); err != nil {
		return fail(err)
	}
	if err := w.Close(); err != nil {
		f.Close()
		os.Remove(tmp)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return path, nil
}

func addDiagnosticText(w *zip.Writer, name, text string) error {
	entry, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
	if err != nil {
		return err
	}
	_, err = io.WriteString(entry, text)
	return err
}

func addDiagnosticFile(w *zip.Writer, name, source string, info os.FileInfo, redactions diagnosticRedactor) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	openedInfo, err := in.Stat()
	if err != nil {
		return err
	}
	if !openedInfo.Mode().IsRegular() || !os.SameFile(info, openedInfo) {
		return fmt.Errorf("file changed while diagnostics were being collected")
	}
	entry, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: info.ModTime()})
	if err != nil {
		return err
	}
	if info.Size() > diagnosticTailBytes {
		if _, err := in.Seek(info.Size()-diagnosticTailBytes, io.SeekStart); err != nil {
			return err
		}
		fmt.Fprintf(entry, "[truncated: last %d of %d bytes]\n", diagnosticTailBytes, info.Size())
	}
	data, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	_, err = io.WriteString(entry, redactDiagnosticText(string(data), redactions))
	return err
}

func sanitizedDiagnosticSettings(dir string) (string, bool) {
	path := settingsPath(dir)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return "", false
	}
	s, err := loadSettings(path)
	value := struct {
		Status           string `json:"status"`
		SchemaVersion    int    `json:"schemaVersion,omitempty"`
		Fullscreen       bool   `json:"fullscreen,omitempty"`
		MemoryMiB        int    `json:"memoryMiB,omitempty"`
		ShareConfigured  bool   `json:"shareConfigured,omitempty"`
		ForwardCount     int    `json:"forwardCount,omitempty"`
		SSHKeyConfigured bool   `json:"sshKeyConfigured,omitempty"`
	}{Status: "valid"}
	if err != nil {
		value.Status = "invalid"
	} else {
		value.SchemaVersion = s.SchemaVersion
		value.Fullscreen = s.Fullscreen
		value.MemoryMiB = s.MemoryMiB
		value.ShareConfigured = s.Share != ""
		value.ForwardCount = len(s.Forwards)
		value.SSHKeyConfigured = s.SSHKey != ""
	}
	data, marshalErr := json.MarshalIndent(value, "", "  ")
	if marshalErr != nil {
		return "", false
	}
	return string(data) + "\n", true
}

// diagnosticRedactor removes what identifies a person or their network from
// every text entry, so a bundle can be attached to a public issue as is.
// Paths are replaced wherever they appear; names only as whole words, so a
// short account name does not eat parts of unrelated log text.
type diagnosticRedactor struct {
	paths []string
	names []string
}

// Names that are also ordinary words in the logs. Redacting them would hide
// more than it protects.
var diagnosticCommonNames = map[string]bool{
	"admin": true, "administrator": true, "default": true, "guest": true,
	"omarchy": true, "owner": true, "public": true, "root": true,
	"system": true, "user": true, "users": true, "windows": true, "workgroup": true,
}

func diagnosticRedactions(dir string) diagnosticRedactor {
	paths := []string{dir, os.Getenv("USERPROFILE"), os.Getenv("LOCALAPPDATA"), os.Getenv("APPDATA"), os.Getenv("TEMP"), os.Getenv("TMP")}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, home)
	}
	// The shared folder and key file can live anywhere, not just in the profile.
	if s, err := loadSettings(settingsPath(dir)); err == nil {
		paths = append(paths, s.Share, s.SSHKey)
	}
	names := []string{os.Getenv("USERNAME"), os.Getenv("COMPUTERNAME"), os.Getenv("USERDOMAIN")}
	names = append(names, hostIdentityNames()...)

	var r diagnosticRedactor
	seen := map[string]bool{}
	for _, value := range paths {
		value = strings.TrimRight(strings.TrimSpace(value), `\/`)
		if len(value) < 3 {
			continue
		}
		for _, form := range []string{value, strings.ReplaceAll(value, `\`, "/"), strings.ReplaceAll(value, `\`, `\\`)} {
			if key := strings.ToLower(form); !seen[key] {
				seen[key] = true
				r.paths = append(r.paths, form)
			}
		}
	}
	for _, value := range names {
		value = strings.TrimSpace(value)
		key := strings.ToLower(value)
		if len(value) < 3 || diagnosticCommonNames[key] || seen[key] {
			continue
		}
		seen[key] = true
		r.names = append(r.names, value)
	}
	sort.Slice(r.paths, func(i, j int) bool { return len(r.paths[i]) > len(r.paths[j]) })
	sort.Slice(r.names, func(i, j int) bool { return len(r.names[i]) > len(r.names[j]) })
	return r
}

// Other accounts' profile folders, in plain or JSON-escaped form.
var diagnosticProfilePath = regexp.MustCompile(`(?i)\b([a-z]:)(\\{1,2}|/)users(\\{1,2}|/)[^\\/\s"'<>|:*?]+`)

// Dotted number runs. Only runs of exactly four are addresses; longer runs
// are versions such as display driver builds.
var diagnosticDottedNumbers = regexp.MustCompile(`\d+(?:\.\d+)+`)

// diagnosticPrivateNetworks are the home, office and VPN ranges a LAN
// address, router or tailnet peer comes from. Public addresses stay: in these
// logs they are servers such as GitHub, and driver versions look the same.
var diagnosticPrivateNetworks = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("169.254.0.0/16"),
}

// QEMU's user network is the same on every machine and explains guest
// networking problems.
var diagnosticGuestNetwork = netip.MustParsePrefix("10.0.2.0/24")

func redactDiagnosticText(text string, r diagnosticRedactor) string {
	asciiText := isASCII(text)
	var lower string
	if asciiText {
		lower = strings.ToLower(text)
	}
	for _, value := range r.paths {
		// Windows paths are case-insensitive, and different APIs do not always
		// preserve their original casing in logs.
		next, changed := replaceCaseInsensitiveLiteral(text, lower, value, "<redacted-path>", asciiText)
		if changed {
			text = next
			if asciiText {
				lower = strings.ToLower(text)
			}
		}
	}
	if strings.ContainsRune(text, ':') {
		next := diagnosticProfilePath.ReplaceAllString(text, "${1}${2}Users${3}<redacted>")
		if next != text {
			text = next
			if asciiText {
				lower = strings.ToLower(text)
			}
		}
	}
	for _, value := range r.names {
		next, changed := replaceDiagnosticWord(text, lower, value, "<redacted-name>", asciiText)
		if changed {
			text = next
			if asciiText {
				lower = strings.ToLower(text)
			}
		}
	}
	if strings.ContainsRune(text, '.') {
		text = diagnosticDottedNumbers.ReplaceAllStringFunc(text, func(match string) string {
			if strings.Count(match, ".") != 3 {
				return match
			}
			addr, err := netip.ParseAddr(match)
			if err != nil || diagnosticGuestNetwork.Contains(addr) {
				return match
			}
			for _, network := range diagnosticPrivateNetworks {
				if network.Contains(addr) {
					return "<redacted-ip>"
				}
			}
			return match
		})
	}
	// Public keys are not private, but their comments commonly contain a user
	// and computer name. The key is not needed to diagnose guest startup.
	const keyPrefix = "tryomarchy.sshkey="
	const keyReplacement = "tryomarchy.sshkey=<redacted>"
	for offset := 0; ; {
		relative := strings.Index(text[offset:], keyPrefix)
		if relative < 0 {
			break
		}
		start := offset + relative
		end := start
		for end < len(text) && text[end] != ' ' && text[end] != '\r' && text[end] != '\n' && text[end] != '\t' {
			end++
		}
		text = text[:start] + keyReplacement + text[end:]
		offset = start + len(keyReplacement)
	}
	return text
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func replaceCaseInsensitiveLiteral(text, lowerText, target, replacement string, asciiText bool) (string, bool) {
	if target == "" {
		return text, false
	}
	if !asciiText || !isASCII(target) {
		next := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(target)).ReplaceAllString(text, replacement)
		return next, next != text
	}
	lowerTarget := strings.ToLower(target)
	idx := strings.Index(lowerText, lowerTarget)
	if idx < 0 {
		return text, false
	}
	var out strings.Builder
	out.Grow(len(text))
	last := 0
	for {
		match := last + idx
		out.WriteString(text[last:match])
		out.WriteString(replacement)
		last = match + len(target)
		idx = strings.Index(lowerText[last:], lowerTarget)
		if idx < 0 {
			break
		}
	}
	out.WriteString(text[last:])
	return out.String(), true
}

// replaceDiagnosticWord replaces word, ignoring case, wherever it is not part
// of a longer word.
func replaceDiagnosticWord(text, lowerText, word, replacement string, asciiText bool) (string, bool) {
	if word == "" {
		return text, false
	}
	isWord := func(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	if asciiText && isASCII(word) {
		lowerWord := strings.ToLower(word)
		var out strings.Builder
		last := 0
		search := 0
		replaced := false
		for search <= len(lowerText)-len(lowerWord) {
			rel := strings.Index(lowerText[search:], lowerWord)
			if rel < 0 {
				break
			}
			start := search + rel
			end := start + len(lowerWord)
			before, _ := utf8.DecodeLastRuneInString(text[:start])
			after, _ := utf8.DecodeRuneInString(text[end:])
			if (start > 0 && isWord(before)) || (end < len(text) && isWord(after)) {
				search = start + 1
				continue
			}
			if !replaced {
				out.Grow(len(text))
				replaced = true
			}
			out.WriteString(text[last:start])
			out.WriteString(replacement)
			last = end
			search = end
		}
		if !replaced {
			return text, false
		}
		out.WriteString(text[last:])
		return out.String(), true
	}
	pattern := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(word))
	var out strings.Builder
	last := 0
	for _, match := range pattern.FindAllStringIndex(text, -1) {
		before, _ := utf8.DecodeLastRuneInString(text[:match[0]])
		after, _ := utf8.DecodeRuneInString(text[match[1]:])
		if (match[0] > 0 && isWord(before)) || (match[1] < len(text) && isWord(after)) {
			continue
		}
		out.WriteString(text[last:match[0]])
		out.WriteString(replacement)
		last = match[1]
	}
	if last == 0 {
		return text, false
	}
	out.WriteString(text[last:])
	return out.String(), true
}

// launcherFacts is the part of the facts file every platform can fill in.
func launcherFacts(cfg *config) map[string]string {
	facts := map[string]string{
		"launcher.version":  currentVersion,
		"launcher.portable": fmt.Sprint(cfg.portable),
		"launcher.noGpu":    fmt.Sprint(cfg.noGpu),
		"launcher.render":   cfg.renderMode,
		"launcher.useGpu":   fmt.Sprint(cfg.useGpu),
		"runtime.id":        cfg.runtimeID,
		"display.drivers":   cfg.displayDriver,
		"time":              time.Now().Format(time.RFC3339),
	}
	for k, v := range gpuLaunchFacts(cfg.dir) {
		facts[k] = v
	}
	facts["qemu.stderr.rendererReport"] = gpuRuntimeReports(filepath.Join(cfg.dir, "vm"))
	for k, v := range hostFacts() {
		facts[k] = v
	}
	return facts
}
