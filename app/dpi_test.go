package main

import "testing"

func TestUIScalePixels(t *testing.T) {
	cases := []struct {
		dpi  uint32
		in   int32
		want int32
	}{
		{0, 100, 100},
		{72, 100, 100},
		{96, 100, 100},
		{96, 0, 0},
		{120, 100, 125},
		{144, 100, 150},
		{144, 15, 23},
		{144, -10, -15},
		{168, 16, 28},
		{192, 560, 1120},
		{999, 10, 50},
	}
	for _, c := range cases {
		if got := newUIScale(c.dpi).px(c.in); got != c.want {
			t.Errorf("dpi %d px(%d) = %d, want %d", c.dpi, c.in, got, c.want)
		}
	}
}

func TestDPIScaleString(t *testing.T) {
	cases := []struct {
		dpi  uint32
		want string
	}{
		{0, "1"},
		{96, "1"},
		{120, "1.25"},
		{144, "1.5"},
		{168, "1.75"},
		{192, "2"},
		{216, "2.25"},
		{240, "2.5"},
		{288, "3"},
	}
	for _, c := range cases {
		if got := dpiScaleString(c.dpi); got != c.want {
			t.Errorf("dpiScaleString(%d) = %q, want %q", c.dpi, got, c.want)
		}
	}
}
