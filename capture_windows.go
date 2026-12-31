package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"winkit/internal/capture"
	"winkit/internal/sysutil"
)

type CaptureService struct{}

type CaptureFrame struct {
	PNG      string           `json:"png"`
	Monitors []capture.Region `json:"monitors"`
	Windows  []capture.Region `json:"windows"`
}

type CaptureProgress struct {
	Height int    `json:"height"`
	Hint   string `json:"hint"`
}

type captureSession struct {
	mu            sync.Mutex
	win           *mygo.Window
	desktop, area image.Rectangle
	frame         CaptureFrame
	scroll        *capture.Scroll
	format, path  string
	stop          context.CancelFunc
	watchdog      *time.Timer
	done          chan struct{}
	recordErr     error
}

var currentCapture atomic.Pointer[captureSession]
var captureCleanup sync.WaitGroup

func encodeScreen(img *image.RGBA) (string, error) {
	var data bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&data, img); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(data.Bytes()), nil
}

// Start is used by the sidebar. Hide the main window only for that entry point.
func (CaptureService) Start() { startCapture(true) }

func startCapture(fromMain bool) {
	s := &captureSession{}
	if !currentCapture.CompareAndSwap(nil, s) {
		return
	}
	go func() {
		var restore bool
		mygo.RunOnMain(func() {
			app.hidePalette()
			restore = fromMain && app.mainWin.IsVisible()
			if restore {
				app.mainWin.Hide()
			}
		})
		finish := func() {
			if currentCapture.CompareAndSwap(s, nil) && restore && !app.quitting {
				app.mainWin.Show()
			}
		}
		fail := func(err error) {
			mygo.RunOnMain(finish)
			mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageError, Message: "无法开始截图", Detail: err.Error()})
		}
		// Let the palette, tray popup and main window finish hiding before capture.
		time.Sleep(110 * time.Millisecond)
		s.desktop = capture.Desktop()
		img, err := capture.Grab(s.desktop)
		if err != nil {
			fail(err)
			return
		}
		s.frame.Windows = capture.Windows(s.desktop)
		s.frame.Monitors = capture.Monitors(s.desktop)
		s.frame.PNG, err = encodeScreen(img)
		if err != nil {
			fail(err)
			return
		}
		mygo.RunOnMain(func() {
			if app.quitting {
				finish()
				return
			}
			w := mygo.NewWindow(mygo.WindowOptions{
				Title: "WinKit 截图", URL: "/?mode=capture", Hidden: true, Frameless: true, AlwaysOnTop: true,
				SkipTaskbar: true, DisableResize: true, DisableMaximize: true, DisableMinimize: true,
				DisableShadow: true, BackgroundColor: "#131824",
			})
			s.win = w
			sysutil.HideWindowBorder(w.NativeHandle())
			w.OnClosed(func() {
				finish()
				captureCleanup.Add(1)
				go func() { defer captureCleanup.Done(); s.cleanup() }()
			})
			if err := capture.Place(w.NativeHandle(), s.desktop); err != nil {
				w.Destroy()
				go fail(err)
				return
			}
			time.AfterFunc(15*time.Second, func() {
				mygo.RunOnMain(func() {
					if currentCapture.Load() == s && !w.IsVisible() {
						w.Destroy()
					}
				})
			})
		})
	}()
}

func (s *captureSession) cleanup() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop != nil {
		s.watchdog.Stop()
		s.stop()
		<-s.done
	}
	if s.path != "" {
		_ = os.Remove(s.path)
	}
}

// Only the transient capture window may fetch its frame or start recording.
func session(ctx context.Context) (*captureSession, error) {
	s := currentCapture.Load()
	w := mygo.CallerWindow(ctx)
	valid := false
	mygo.RunOnMain(func() { valid = s != nil && w != nil && s.win == w && !w.IsDestroyed() })
	if !valid {
		return nil, errors.New("截图已结束")
	}
	return s, nil
}

func (CaptureService) Frame(ctx context.Context) (CaptureFrame, error) {
	s, err := session(ctx)
	if err != nil {
		return CaptureFrame{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	frame := s.frame
	s.frame = CaptureFrame{}
	return frame, nil
}

func (CaptureService) Show(ctx context.Context) error {
	s, err := session(ctx)
	if err != nil {
		return err
	}
	s.win.Show()
	s.win.Focus()
	return nil
}

func (CaptureService) Close(ctx context.Context) {
	if s, err := session(ctx); err == nil {
		s.win.Close()
	}
}

func savePath(w *mygo.Window, ext string) (string, error) {
	name := "WinKit-" + time.Now().Format("20060102-150405") + "." + ext
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: w, Title: "另存为 " + strings.ToUpper(ext), DefaultPath: name,
		Filters: []mygo.FileFilter{{Name: strings.ToUpper(ext), Extensions: []string{ext}}}})
	if err == nil && path != "" && !strings.EqualFold(filepath.Ext(path), "."+ext) {
		return "", fmt.Errorf("请选择 .%s 文件名", ext)
	}
	return path, err
}

func (CaptureService) Export(ctx context.Context, encoded string, save bool) (bool, error) {
	s, err := session(ctx)
	if err != nil {
		return false, err
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return false, err
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 32767 || cfg.Height > 32767 || cfg.Width*cfg.Height > 64<<20 {
		return false, errors.New("无效的截图")
	}
	if !save {
		return true, mygo.Clipboard.WriteImage(data)
	}
	path, err := savePath(s.win, "png")
	if path == "" || err != nil {
		return false, err
	}
	return true, os.WriteFile(path, data, 0600)
}

func (s *captureSession) editor(bounds image.Rectangle) {
	mygo.RunOnMain(func() {
		if s.win.IsDestroyed() {
			return
		}
		s.win.SetContentProtection(false)
		_ = capture.Place(s.win.NativeHandle(), bounds)
		s.win.Show()
		s.win.Focus()
	})
}

func (CaptureService) Begin(ctx context.Context, region capture.Region, format string) (err error) {
	s, err := session(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scroll != nil || s.stop != nil {
		return errors.New("已有任务运行中")
	}
	area := region.Rect().Add(s.desktop.Min)
	if area.Empty() || !area.In(s.desktop) || area.Dx() < 64 || area.Dy() < 64 {
		return errors.New("请框选至少 64 × 64 像素的区域")
	}
	if format != "scroll" && format != "mp4" && format != "gif" {
		return errors.New("未知截图模式")
	}
	if format == "mp4" {
		// H.264 4:2:0 requires even dimensions. Never include pixels outside the selection.
		area.Max.X -= area.Dx() % 2
		area.Max.Y -= area.Dy() % 2
	}
	s.area = area
	mygo.RunOnMain(func() {
		if s.win.IsDestroyed() {
			err = errors.New("截图已结束")
			return
		}
		s.win.Hide()
		err = capture.Controller(s.win.NativeHandle(), s.desktop, area)
		if err == nil {
			s.win.ShowInactive()
		}
	})
	defer func() {
		if err != nil {
			s.editor(s.desktop)
		}
	}()
	if err != nil {
		return err
	}
	time.Sleep(140 * time.Millisecond)
	if ctx.Err() != nil || currentCapture.Load() != s {
		return errors.New("截图已结束")
	}
	if format == "scroll" {
		img, e := capture.Grab(area)
		if e != nil {
			return e
		}
		s.scroll = &capture.Scroll{}
		return s.scroll.Add(img)
	}
	temp, err := os.CreateTemp("", "winkit-*."+format)
	if err != nil {
		return err
	}
	temp.Close()
	s.path, s.format = temp.Name(), format
	recording, cancel := context.WithCancel(context.Background())
	s.stop = cancel
	s.done = make(chan struct{})
	ready := make(chan error, 1)
	go func() {
		s.recordErr = capture.Record(recording, area, format, s.path, ready)
		close(s.done)
	}()
	if err = <-ready; err != nil {
		cancel()
		<-s.done
		s.stop = nil
		os.Remove(s.path)
		s.path = ""
	} else {
		// Do not continue recording if the controller's WebView stops responding.
		s.watchdog = time.AfterFunc(15*time.Second, cancel)
	}
	return err
}

func (CaptureService) Tick(ctx context.Context) (CaptureProgress, error) {
	s, err := session(ctx)
	if err != nil {
		return CaptureProgress{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var p CaptureProgress
	if s.scroll != nil {
		img, err := capture.Grab(s.area)
		if err != nil {
			return p, err
		}
		if err = s.scroll.Add(img); err != nil {
			p.Hint = err.Error()
		}
		p.Height = s.scroll.Image.Rect.Dy()
	} else if s.stop != nil {
		select {
		case <-s.done:
			if s.recordErr != nil {
				return p, s.recordErr
			}
			return p, errors.New("录制已中止，请点击停止并保存")
		default:
			s.watchdog.Reset(15 * time.Second)
		}
	}
	return p, nil
}

func (CaptureService) FinishScroll(ctx context.Context) (string, error) {
	s, err := session(ctx)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scroll == nil {
		return "", errors.New("没有长截图")
	}
	data, err := encodeScreen(s.scroll.Image)
	if err != nil {
		return "", err
	}
	s.scroll = nil
	s.editor(capture.BestMonitor(s.desktop, s.area))
	return data, nil
}

func (CaptureService) SaveRecording(ctx context.Context) (bool, error) {
	s, err := session(ctx)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop == nil {
		return false, errors.New("没有录制任务")
	}
	s.watchdog.Stop()
	s.stop()
	<-s.done
	if s.recordErr != nil {
		return false, s.recordErr
	}
	path, err := savePath(s.win, s.format)
	if err != nil || path == "" {
		return false, err
	}
	src, err := os.Open(s.path)
	if err != nil {
		return false, err
	}
	defer src.Close()
	dst, err := os.Create(path)
	if err != nil {
		return false, err
	}
	_, err = io.Copy(dst, src)
	return true, errors.Join(err, dst.Close())
}

func (CaptureService) Recognize(ctx context.Context, encoded string) (string, error) {
	if _, err := session(ctx); err != nil {
		return "", err
	}
	return capture.Recognize(ctx, encoded)
}

func (CaptureService) Translate(ctx context.Context, text string) (string, error) {
	if _, err := session(ctx); err != nil {
		return "", err
	}
	return capture.Translate(ctx, text)
}

func (CaptureService) CopyText(ctx context.Context, text string) error {
	if _, err := session(ctx); err != nil {
		return err
	}
	mygo.Clipboard.WriteText(text)
	return nil
}
