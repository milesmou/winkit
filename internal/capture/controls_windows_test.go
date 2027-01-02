package capture

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAutoScrollStopsAndPauses(t *testing.T) {
	var sc AutoScroll
	now := time.Now()
	n := 0
	send := func() (bool, error) { n++; return true, nil }
	outside := func() (bool, error) { return false, nil }
	if tip, keep := sc.Step(now, 400, outside); tip == "" || !keep {
		t.Fatal("cursor outside should wait")
	}
	sc.Step(now, 400, send)
	sc.Step(now.Add(20*time.Millisecond), 400, send)
	if n != 1 {
		t.Fatal("too many wheel events", n)
	}
	for i, h := range []int{480, 560, 560, 560, 560} {
		if _, keep := sc.Step(now.Add(time.Duration(i+1)*time.Second), h, send); !keep {
			t.Fatal("stopped before reaching bottom")
		}
	}
	if tip, keep := sc.Step(now.Add(6*time.Second), 560, send); keep || tip == "" || n != 6 {
		t.Fatal("did not stop at bottom", tip, n)
	}
}

func TestScrollPreview(t *testing.T) {
	for _, size := range []image.Point{{X: 200, Y: 1400}, {X: 1024, Y: 96}, {X: 200, Y: 120}} {
		img := image.NewRGBA(image.Rectangle{Max: size})
		img.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
		scroll := Scroll{Image: img}
		small := scroll.Preview()
		if small.Rect.Dx() > 414 || small.Rect.Dy() > 448 || small.Rect.Empty() || small.RGBAAt(0, 0) != img.RGBAAt(0, 0) {
			t.Fatal("invalid preview", size, small.Rect)
		}
	}
}

func TestRecordingPauseExcludesTime(t *testing.T) {
	now := time.Now()
	clock := Timeline{started: now.Add(-10 * time.Second), paused: now.Add(-7 * time.Second)}
	clock.Pause(true)
	if elapsed, paused := clock.State(); !paused || elapsed != 3*time.Second {
		t.Fatal("bad pause", elapsed)
	}
	clock.Pause(false)
	clock.Pause(false)
	if elapsed, paused := clock.State(); paused || elapsed < 3*time.Second || elapsed >= 4*time.Second {
		t.Fatal("paused time included", elapsed)
	}
}

func TestPreviewCanBeRemovedWhileOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.mp4")
	if err := os.WriteFile(path, []byte("clip"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := OpenPreview(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
}
