//go:build windows

package main

import (
	"sync"
	"syscall"
	"unsafe"
)

var (
	shcore                         = syscall.NewLazyDLL("shcore.dll")
	procSetProcessDpiAwarenessCtx  = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDpiAwareness     = shcore.NewProc("SetProcessDpiAwareness")
	procGetDpiForMonitor           = shcore.NewProc("GetDpiForMonitor")
	procGetDpiForWindow            = user32.NewProc("GetDpiForWindow")
	procGetDpiForSystem            = user32.NewProc("GetDpiForSystem")
	procGetSystemMetricsForDpi     = user32.NewProc("GetSystemMetricsForDpi")
	procAdjustWindowRectExForDpi   = user32.NewProc("AdjustWindowRectExForDpi")
	procMonitorFromPoint           = user32.NewProc("MonitorFromPoint")
	initDPIAwarenessOnce           sync.Once
)

const (
	dpiAwarenessContextPerMonitorAwareV2 = ^uintptr(3) // (DPI_AWARENESS_CONTEXT)-4
	processPerMonitorDPIAware            = 2
	mdtEffectiveDPI                      = 0
	monitorDefaultToPrimary              = 1
)

// initProcessDPIAwareness ensures TryOmarchy.exe runs Per-Monitor v2 DPI-aware
// even when launched as a test binary without the embedded application manifest.
func initProcessDPIAwareness() {
	initDPIAwarenessOnce.Do(func() {
		if procSetProcessDpiAwarenessCtx.Find() == nil {
			if ok, _, _ := procSetProcessDpiAwarenessCtx.Call(dpiAwarenessContextPerMonitorAwareV2); ok != 0 {
				return
			}
		}
		if procSetProcessDpiAwareness.Find() == nil {
			_, _, _ = procSetProcessDpiAwareness.Call(processPerMonitorDPIAware)
		}
	})
}

func systemDPI() uint32 {
	if procGetDpiForSystem.Find() == nil {
		if dpi, _, _ := procGetDpiForSystem.Call(); dpi >= uintptr(minimumDPI) && dpi <= uintptr(maximumDPI) {
			return uint32(dpi)
		}
	}
	return baseDPI
}

func dpiForMonitor(monitor uintptr) uint32 {
	if monitor != 0 && procGetDpiForMonitor.Find() == nil {
		var x, y uint32
		if hr, _, _ := procGetDpiForMonitor.Call(monitor, mdtEffectiveDPI, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y))); hr == 0 && x >= minimumDPI && x <= maximumDPI {
			return x
		}
	}
	return systemDPI()
}

func dpiForWindow(hwnd uintptr) uint32 {
	if hwnd != 0 && procGetDpiForWindow.Find() == nil {
		if dpi, _, _ := procGetDpiForWindow.Call(hwnd); dpi >= uintptr(minimumDPI) && dpi <= uintptr(maximumDPI) {
			return uint32(dpi)
		}
	}
	return primaryMonitorDPI()
}

func primaryMonitorDPI() uint32 {
	if procMonitorFromPoint.Find() == nil {
		// POINT{0, 0} packs as a single 64-bit value 0 on amd64.
		if mon, _, _ := procMonitorFromPoint.Call(0, monitorDefaultToPrimary); mon != 0 {
			return dpiForMonitor(mon)
		}
	}
	return systemDPI()
}

func systemMetricForDPI(index int, dpi uint32) int32 {
	d := newUIScale(dpi).dpi()
	if procGetSystemMetricsForDpi.Find() == nil {
		v, _, _ := procGetSystemMetricsForDpi.Call(uintptr(index), uintptr(d))
		return int32(v)
	}
	v, _, _ := procGetSystemMetrics.Call(uintptr(index))
	return int32(v)
}

func adjustWindowRectForDPI(rect *[4]int32, style, exStyle uintptr, dpi uint32) {
	d := newUIScale(dpi).dpi()
	if procAdjustWindowRectExForDpi.Find() == nil {
		if ok, _, _ := procAdjustWindowRectExForDpi.Call(uintptr(unsafe.Pointer(rect)), style, 0, exStyle, uintptr(d)); ok != 0 {
			return
		}
	}
	procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(rect)), style, 0, exStyle)
}

func createScaledUIFont(dpi uint32, size, weight int, name string) uintptr {
	scaled := int(newUIScale(dpi).px(int32(size)))
	if scaled < 1 {
		scaled = 1
	}
	face, _ := syscall.UTF16PtrFromString(name)
	font, _, _ := procCreateFontW.Call(^uintptr(scaled-1), 0, 0, 0, uintptr(weight), 0, 0, 0, 0, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
	return font
}
