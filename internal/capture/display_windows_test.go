package capture

import (
	"image"
	"testing"
)

func TestPreviewRectDPI(t *testing.T) {
	for _, tc := range []struct{ w, h, dpi, width, height int }{
		{1920, 1080, 96, 820, 580},
		{1920, 1080, 120, 1025, 725},
		{2560, 1440, 144, 1230, 870},
		{3840, 2160, 168, 1435, 1015},
		{3840, 2160, 192, 1640, 1160},
		{1920, 1080, 192, 1640, 1080},
	} {
		screen := image.Rect(-tc.w, -50, 0, tc.h-50)
		r := previewRect(screen, tc.dpi)
		if !r.In(screen) || r.Dx() != tc.width || r.Dy() != tc.height || r.Min.X != screen.Min.X+(tc.w-r.Dx())/2 || r.Min.Y != screen.Min.Y+(tc.h-r.Dy())/2 {
			t.Errorf("%+v: %v", tc, r)
		}
	}
}
