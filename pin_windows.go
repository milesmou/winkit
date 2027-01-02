package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"math"
	"time"

	"github.com/egoist/mygo"
	"winkit/internal/sysutil"
)

// Only the originating capture can add a pin. A pin can only fetch its own
// pixels and control its own window. All map access is on the UI thread.
type pin struct {
	data          []byte
	width, height int
}

var pins = map[*mygo.Window]pin{}

func pinBounds(area, anchor mygo.Rectangle, width, height int, scale float64) mygo.Rectangle {
	// DIPs for window placement, physical pixels for source dimensions.
	scale = min(scale, float64(area.Width)/float64(width), float64(area.Height)/float64(height))
	w := min(area.Width, max(116, int(math.Round(float64(width)*scale))))
	h := min(area.Height, max(48, int(math.Round(float64(height)*scale))))
	return mygo.Rectangle{X: max(area.X, min(anchor.X+(anchor.Width-w)/2, area.X+area.Width-w)), Y: max(area.Y, min(anchor.Y+(anchor.Height-h)/2, area.Y+area.Height-h)), Width: w, Height: h}
}

func (CaptureService) Pin(ctx context.Context, encoded string) error {
	s, err := session(ctx)
	if err != nil {
		return err
	}
	data, cfg, err := decodeCapture(encoded)
	if err != nil {
		return err
	}
	mygo.RunOnMain(func() {
		if app.quitting || currentCapture.Load() != s {
			err = errors.New("截图已结束")
			return
		}
		if len(pins) >= 10 {
			err = errors.New("请先关闭一张贴图，最多同时保留 10 张")
			return
		}
		d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
		area := d.WorkArea
		ratio := min(1/max(d.ScaleFactor, 1), float64(area.Width)*0.8/float64(cfg.Width), float64(area.Height)*0.8/float64(cfg.Height))
		r := pinBounds(area, area, cfg.Width, cfg.Height, ratio)
		w := mygo.NewWindow(mygo.WindowOptions{Title: "WinKit 贴图", URL: "/?mode=pin", Hidden: true, AlwaysOnTop: true, Frameless: true, SkipTaskbar: true, DisableResize: true, DisableMaximize: true, DisableMinimize: true, Width: r.Width, Height: r.Height, BackgroundColor: "#171b22"})
		pins[w] = pin{data, cfg.Width, cfg.Height}
		sysutil.HideWindowBorder(w.NativeHandle())
		w.SetBounds(r)
		w.OnClosed(func() { delete(pins, w) })
		time.AfterFunc(15*time.Second, func() {
			mygo.RunOnMain(func() {
				if _, ok := pins[w]; ok && !w.IsVisible() {
					w.Destroy()
				}
			})
		})
	})
	return err
}

func (CaptureService) PinImage(ctx context.Context) string {
	w := mygo.CallerWindow(ctx)
	var data []byte
	mygo.RunOnMain(func() { data = pins[w].data })
	return base64.StdEncoding.EncodeToString(data)
}

func (CaptureService) PinAction(ctx context.Context, action string, value int) (err error) {
	w := mygo.CallerWindow(ctx)
	var data []byte
	mygo.RunOnMain(func() {
		p, ok := pins[w]
		if !ok {
			return
		}
		switch action {
		case "show":
			w.Show()
		case "close":
			w.Destroy()
		case "opacity":
			w.SetOpacity(float64(max(20, min(100, value))) / 100)
		case "zoom":
			r := w.Bounds()
			d := mygo.Screen.DisplayNearestPoint(mygo.Point{X: r.X + r.Width/2, Y: r.Y + r.Height/2})
			w.SetBounds(pinBounds(d.WorkArea, r, p.width, p.height, float64(max(1, min(value, 500)))/100/max(1, d.ScaleFactor)))
		case "copy", "save":
			data = p.data
		}
	})
	if data != nil {
		_, err = exportPNG(w, data, action == "save")
	}
	return
}

func decodeCapture(encoded string) ([]byte, image.Config, error) {
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, image.Config{}, err
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 32767 || cfg.Height > 32767 || cfg.Width*cfg.Height > 64<<20 {
		return nil, image.Config{}, errors.New("无效的截图")
	}
	return data, cfg, nil
}
