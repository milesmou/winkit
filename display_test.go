package main

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestDisplaySizes(t *testing.T) {
	for _, size := range [][2]int{{1920, 1080}, {2560, 1440}, {3840, 2160}} {
		for _, percent := range []int{100, 125, 150, 175, 200, 225, 250, 300} {
			area := mygo.Rectangle{X: -size[0] * 100 / percent, Y: -120, Width: size[0] * 100 / percent, Height: size[1]*100/percent - 48}
			w, h := mainSize(area)
			panel := launcherBounds(area)
			if w > area.Width || h > area.Height || w < min(mainMinWidth, area.Width) || h < min(mainMinHeight, area.Height) ||
				panel != fitBounds(panel, area) || panel.Width < 600 || panel.Height < 280 {
				t.Errorf("%v at %d%%: %dx%d and %+v exceed %+v", size, percent, w, h, panel, area)
			}
		}
	}
	for _, tc := range [][4]int{{1920, 1032, 1080, 460}, {2048, 1104, 1280, 538}, {2560, 1392, 1280, 538}, {3840, 2112, 1440, 610}} {
		area := mygo.Rectangle{Width: tc[0], Height: tc[1]}
		w, _ := mainSize(area)
		if w != tc[2] || launcherBounds(area).Height != tc[3] {
			t.Error(tc)
		}
	}
}

func TestDisplayChange(t *testing.T) {
	area := mygo.Rectangle{X: -960, Y: 32, Width: 960, Height: 492}
	big := mygo.Rectangle{X: 1200, Y: -420, Width: 1440, Height: 960}
	if got := fitBounds(big, area); got != area {
		t.Fatal(got)
	}
	saved := mygo.Rectangle{X: -900, Y: 40, Width: 820, Height: 460}
	if got := fitBounds(saved, area); got != saved {
		t.Fatal(got)
	}
}
