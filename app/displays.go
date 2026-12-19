package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const (
	maximumGuestDisplays = 16
	// fullscreenDisplayAll puts a fullscreen guest display on every connected
	// Windows monitor, arranged to match Windows Display Settings.
	fullscreenDisplayAll = "all"
)

// guestDisplayOutput describes the physical dimensions, desktop position and
// Windows DPI of one guest output for the current boot.
type guestDisplayOutput struct {
	Width, Height int
	X, Y          int32
	DPI           uint32
}

func isAllDisplaysFullscreen(fullscreen bool, fullscreenDisplay string) bool {
	return fullscreen && fullscreenDisplay == fullscreenDisplayAll
}

// guestDisplayDeviceID names the GPU of a guest with several displays. Each
// display's tablet binds to one of its heads.
const guestDisplayDeviceID = "gpu0"

func guestDisplayCount(count int) int {
	if count == 0 {
		return 1
	}
	return count
}

// displayDevice describes the guest GPU. Blob resources and hostmem stay on
// without Venus: virgl maps host-visible buffers through the same window.
func displayDevice(cfg *config, hostmem uint64) string {
	if guestDisplayCount(cfg.displays) == 1 {
		if cfg.useGpu {
			device := "virtio-vga-gl,blob=on,hostmem=" + strconv.FormatUint(hostmem, 10)
			if cfg.venus {
				device += ",venus=on"
			}
			return device
		}
		return "virtio-gpu-pci,id=gpu0"
	}
	width, height := clampDisplaySize(cfg.displayWidth, cfg.displayHeight)
	outputs := make([]map[string]any, guestDisplayCount(cfg.displays))
	for i := range outputs {
		ow, oh := width, height
		if i < len(cfg.displayOutputs) {
			ow, oh = clampDisplaySize(cfg.displayOutputs[i].Width, cfg.displayOutputs[i].Height)
		}
		outputs[i] = map[string]any{"name": fmt.Sprintf("Omarchy %d", i+1), "xres": ow, "yres": oh}
	}
	device := map[string]any{"driver": "virtio-gpu-pci", "id": guestDisplayDeviceID, "max_outputs": len(outputs), "outputs": outputs}
	if cfg.useGpu {
		device["driver"] = "virtio-vga-gl"
		device["blob"] = true
		device["hostmem"] = hostmem
		if cfg.venus {
			device["venus"] = true
		}
	}
	data, _ := json.Marshal(device)
	return string(data)
}

// tabletDevices gives the guest its pointer. QEMU reports a window's pointer
// as 0 to 100% of that window, and a single tablet spreads that over the
// whole guest layout, so with several displays each display gets a tablet
// bound to its head. The serial tells the guest which output the tablet
// belongs to: head N is the guest's Virtual-(N+1).
//
// A tablet binds to its head when it is created, and quietly stays unbound
// when the GPU does not exist yet. QEMU creates every -device given as JSON
// after all the others, and the GPU is JSON, so the tablets are JSON too and
// follow it.
func tabletDevices(cfg *config) []string {
	count := guestDisplayCount(cfg.displays)
	if count == 1 {
		return []string{"-device", "virtio-tablet-pci"}
	}
	args := make([]string, 0, 2*count)
	for head := range count {
		data, _ := json.Marshal(map[string]any{"driver": "virtio-tablet-pci", "display": guestDisplayDeviceID, "head": head, "serial": headTabletSerial(head)})
		args = append(args, "-device", string(data))
	}
	return args
}

func headTabletSerial(head int) string {
	return fmt.Sprintf("try-omarchy-head-%d", head)
}

// displayWindowTitle is the title of the window showing guest display index.
func displayWindowTitle(index int) string {
	if index == 0 {
		return appTitle
	}
	return fmt.Sprintf("%s display %d", appTitle, index+1)
}

// isRunningInstanceWindow reports whether a window with this class and title
// is a running Try Omarchy: its VM window (under our title or QEMU's), or the
// setup window shown while Omarchy prepares and starts.
func isRunningInstanceWindow(class, title string) bool {
	if class == "TryOmarchySetup" {
		return true
	}
	if _, ok := displayIndexFromTitle(title); ok {
		return class == "SDL_app"
	}
	return class == "SDL_app" && (title == appTitle || strings.HasPrefix(title, appTitle+" display "))
}

func displayIndexFromTitle(title string) (int, bool) {
	prefix := "QEMU (" + appTitle + "-"
	if !strings.HasPrefix(title, prefix) {
		return 0, false
	}
	tail := strings.TrimPrefix(title, prefix)
	end := strings.IndexByte(tail, ')')
	if end < 1 {
		return 0, false
	}
	index, err := strconv.Atoi(tail[:end])
	return index, err == nil && index >= 0 && index < maximumGuestDisplays
}

// displayTitleGrabbed reports QEMU's SDL grab state from the title it writes
// when the grab changes. The launcher rewrites that title immediately, so this
// is read by the window-event hook before the replacement.
func displayTitleGrabbed(title string) bool {
	return strings.Contains(title, " to exit grab")
}

func displayPlacementFilename(index int) string {
	if index == 0 {
		return windowPlacementFilename
	}
	return fmt.Sprintf("window-placement-display-%d.json", index+1)
}

func initialDisplayPlacement(index int, monitors []screenRect) *windowPlacement {
	if len(monitors) == 0 {
		return nil
	}
	monitor := monitors[index%len(monitors)]
	if index < len(monitors) {
		return &windowPlacement{Normal: screenRect{monitor.Left + 24, monitor.Top + 24, monitor.Right - 24, monitor.Bottom - 24}, Maximized: true}
	}
	// Extra virtual displays on one physical monitor remain independently usable.
	offset := int32(24 * (1 + index%5))
	return &windowPlacement{Normal: screenRect{monitor.Left + offset, monitor.Top + offset, monitor.Right - 24, monitor.Bottom - 24}}
}

func clampDisplaySize(width, height int) (int, int) {
	if width < 640 || width > 8192 {
		width = 1920
	}
	if height < 480 || height > 8192 {
		height = 1080
	}
	return width, height
}

// planGuestDisplayOutputs resolves the effective guest display count and each
// output's physical size, position and Windows DPI for one boot.
func planGuestDisplayOutputs(fullscreen bool, fullscreenDisplay string, configuredDisplays int, monitors []hostMonitor, placement *windowPlacement, fallbackW, fallbackH int, multiDisplayRuntime bool) (int, []guestDisplayOutput) {
	if len(monitors) == 0 {
		w, h := clampDisplaySize(fallbackW, fallbackH)
		count := guestDisplayCount(configuredDisplays)
		if !multiDisplayRuntime {
			count = 1
		}
		outputs := make([]guestDisplayOutput, count)
		for i := range outputs {
			outputs[i] = guestDisplayOutput{Width: w, Height: h, DPI: baseDPI}
		}
		return count, outputs
	}

	if isAllDisplaysFullscreen(fullscreen, fullscreenDisplay) {
		count := 1
		if multiDisplayRuntime {
			count = min(len(monitors), maximumGuestDisplays)
		}
		outputs := make([]guestDisplayOutput, count)
		for i := range count {
			m := monitors[i]
			w, h := clampDisplaySize(int(m.Bounds.width()), int(m.Bounds.height()))
			outputs[i] = guestDisplayOutput{Width: w, Height: h, X: m.Bounds.Left, Y: m.Bounds.Top, DPI: newUIScale(m.DPI).dpi()}
		}
		return count, outputs
	}

	count := guestDisplayCount(configuredDisplays)
	if !multiDisplayRuntime {
		count = 1
	}
	outputs := make([]guestDisplayOutput, count)
	if fullscreen {
		first := 0
		for i, m := range monitors {
			if m.Primary {
				first = i
			}
			if fullscreenDisplay != "" && m.Name == fullscreenDisplay {
				first = i
				break
			}
		}
		for i := range count {
			m := monitors[(first+i)%len(monitors)]
			w, h := clampDisplaySize(int(m.Bounds.width()), int(m.Bounds.height()))
			outputs[i] = guestDisplayOutput{Width: w, Height: h, X: m.Bounds.Left, Y: m.Bounds.Top, DPI: newUIScale(m.DPI).dpi()}
		}
		return count, outputs
	}

	conW, conH := windowedConsoleSize(placement, monitors)
	conW, conH = clampDisplaySize(conW, conH)
	primaryMon := monitors[0]
	if placement != nil {
		if m := placementMonitor(placement.screenPlacement(monitors).Normal, monitors); m.Bounds.width() > 0 {
			primaryMon = m
		}
	}
	outputs[0] = guestDisplayOutput{Width: conW, Height: conH, X: primaryMon.Bounds.Left, Y: primaryMon.Bounds.Top, DPI: newUIScale(primaryMon.DPI).dpi()}
	for i := 1; i < count; i++ {
		m := monitors[i%len(monitors)]
		w, h := clampDisplaySize(int(m.Work.width()), int(m.Work.height()))
		outputs[i] = guestDisplayOutput{Width: w, Height: h, X: m.Bounds.Left, Y: m.Bounds.Top, DPI: newUIScale(m.DPI).dpi()}
	}
	return count, outputs
}

// hostDisplaysCmdline encodes the host's Windows display scale (and, for
// multi-monitor fullscreen, physical monitor layout) as a kernel command-line
// parameter read by omarchy-native-display-sync.
func hostDisplaysCmdline(outputs []guestDisplayOutput, includeLayout bool) string {
	if len(outputs) == 0 {
		return ""
	}
	if len(outputs) == 1 {
		if newUIScale(outputs[0].DPI).dpi() <= baseDPI {
			return ""
		}
		return " tryomarchy.displays=" + dpiScaleString(outputs[0].DPI)
	}
	parts := make([]string, len(outputs))
	for i, out := range outputs {
		scale := dpiScaleString(out.DPI)
		if includeLayout && out.Width > 0 && out.Height > 0 {
			parts[i] = fmt.Sprintf("%s@%d,%d,%dx%d", scale, out.X, out.Y, out.Width, out.Height)
		} else {
			parts[i] = scale
		}
	}
	return " tryomarchy.displays=" + strings.Join(parts, "/")
}
