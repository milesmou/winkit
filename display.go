package main

import "github.com/egoist/mygo"

// MyGo screen coordinates are already in DIPs. Applying the monitor's DPI
// again would make a 4K desktop at 200% larger than a 1080p desktop at 100%.
const (
	mainMinWidth  = 760
	mainMinHeight = 380
)

func usableArea(area mygo.Rectangle) mygo.Rectangle {
	if area.Width <= 0 || area.Height <= 0 {
		return mygo.Rectangle{Width: 1920, Height: 1032}
	}
	return area
}

// Choose both defaults from the same logical work area. StateKey takes
// precedence over the main window's first-run size.
func displaySizes(area mygo.Rectangle) (main, launcher mygo.Size) {
	switch {
	case area.Width >= 3000 && area.Height >= 1500:
		return mygo.Size{Width: 1440, Height: 960}, mygo.Size{Width: 840, Height: 610}
	case area.Width >= 2000 && area.Height >= 1060:
		return mygo.Size{Width: 1280, Height: 840}, mygo.Size{Width: 760, Height: 538}
	default:
		return mygo.Size{Width: 1080, Height: 720}, mygo.Size{Width: 680, Height: 460}
	}
}

func mainSize(area mygo.Rectangle) (int, int) {
	size, _ := displaySizes(area)
	w := min(size.Width, area.Width, max(mainMinWidth, area.Width-48))
	h := min(size.Height, area.Height, max(mainMinHeight, area.Height-32))
	return w, h
}

func launcherBounds(area mygo.Rectangle) mygo.Rectangle {
	area = usableArea(area)
	_, size := displaySizes(area)
	w, h := size.Width, size.Height
	w, h = min(w, max(1, area.Width-24)), min(h, max(1, area.Height-24))
	return mygo.Rectangle{X: area.X + (area.Width-w)/2, Y: area.Y + (area.Height-h)/4, Width: w, Height: h}
}

func fitBounds(r, area mygo.Rectangle) mygo.Rectangle {
	if area.Width <= 0 || area.Height <= 0 {
		return r
	}
	r.Width = min(r.Width, area.Width)
	r.Height = min(r.Height, area.Height)
	r.X = max(area.X, min(r.X, area.X+area.Width-r.Width))
	r.Y = max(area.Y, min(r.Y, area.Y+area.Height-r.Height))
	return r
}

// Keep user sizing and the native maximize/snap behavior. Recheck on show
// and display changes instead of polling or interfering with a drag.
func fitMain(w *mygo.Window) {
	if w == nil || w.IsDestroyed() || w.IsMaximized() || w.IsMinimized() || w.IsFullScreen() {
		return
	}
	r := w.Bounds()
	area := mygo.Screen.DisplayMatching(r).WorkArea
	if next := fitBounds(r, area); next != r {
		w.SetBounds(next)
	}
}

func (a *winKitApp) displaysChanged() {
	if a.quitting {
		return
	}
	fitMain(a.mainWin)
	if w := a.panelWin; w != nil && w.IsVisible() {
		w.SetBounds(launcherBounds(mygo.Screen.DisplayMatching(w.Bounds()).WorkArea))
	}
	for w := range pins {
		r := w.Bounds()
		if next := fitBounds(r, mygo.Screen.DisplayMatching(r).WorkArea); next != r {
			w.SetBounds(next)
		}
	}
}
