package main

import (
	"fmt"
	"math"
	"strings"
)

const (
	baseDPI    uint32 = 96
	minimumDPI uint32 = 96
	maximumDPI uint32 = 480
)

// uiScale converts 96-DPI design coordinates into physical pixels for a
// monitor's effective DPI. Zero or out-of-range values clamp cleanly so tests
// and older Windows builds always render readable controls.
type uiScale uint32

func newUIScale(dpi uint32) uiScale {
	if dpi < minimumDPI {
		return uiScale(baseDPI)
	}
	if dpi > maximumDPI {
		return uiScale(maximumDPI)
	}
	return uiScale(dpi)
}

func (s uiScale) dpi() uint32 {
	if s < uiScale(minimumDPI) {
		return baseDPI
	}
	if s > uiScale(maximumDPI) {
		return maximumDPI
	}
	return uint32(s)
}

// px scales a 96-DPI pixel count to the target DPI, rounding halves away from
// zero and preserving zero.
func (s uiScale) px(v int32) int32 {
	if v == 0 {
		return 0
	}
	d := int64(s.dpi())
	if d == int64(baseDPI) {
		return v
	}
	if v > 0 {
		return int32((int64(v)*d + int64(baseDPI)/2) / int64(baseDPI))
	}
	return int32((int64(v)*d - int64(baseDPI)/2) / int64(baseDPI))
}

func (s uiScale) u(v int32) uintptr {
	return uintptr(s.px(v))
}

// dpiScaleString formats a Windows monitor DPI as a decimal scale factor for
// the guest display sync (for example 96 -> "1", 120 -> "1.25", 144 -> "1.5",
// 192 -> "2").
func dpiScaleString(dpi uint32) string {
	d := newUIScale(dpi).dpi()
	if d == baseDPI {
		return "1"
	}
	scale := float64(d) / float64(baseDPI)
	text := fmt.Sprintf("%.4f", math.Round(scale*10000)/10000)
	text = strings.TrimRight(text, "0")
	text = strings.TrimRight(text, ".")
	if text == "" {
		return "1"
	}
	return text
}

// windowFrameForDPI estimates the non-client frame width and height of an
// ordinary resizable Windows window at dpi. At 96 DPI this matches the
// measured 16 x 39 pixel constants.
func windowFrameForDPI(dpi uint32) (width, height int32) {
	s := newUIScale(dpi)
	return s.px(windowFrameWidth), s.px(windowFrameHeight)
}
