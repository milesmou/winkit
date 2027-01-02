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
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"winkit/internal/capture"
	"winkit/internal/management"
	"winkit/internal/safefile"
	"winkit/internal/sysutil"
)

type CaptureService struct{}

type CaptureFrame struct {
	Pointer  capture.CursorPoint `json:"pointer"`
	PNG      string              `json:"png"`
	Monitors []capture.Region    `json:"monitors"`
	Windows  []capture.Region    `json:"windows"`
}

type CaptureProgress struct {
	Movable  bool   `json:"movable"`
	Height   int    `json:"height"`
	Preview  string `json:"preview,omitempty"`
	StopAuto bool   `json:"stopAuto,omitempty"`
	Elapsed  int    `json:"elapsed"`
	Paused   bool   `json:"paused"`
	Hint     string `json:"hint"`
}

type captureSession struct {
	popupTargets    []popupTarget
	mu              sync.Mutex
	win             *mygo.Window
	desktop, area   image.Rectangle
	frame           CaptureFrame
	scroll          *capture.Scroll
	auto            capture.AutoScroll
	thumbnailHeight int
	timeline        *capture.Timeline
	movable         bool
	outline         capture.Outline // Only on the main thread.
	finalized       bool
	format, path    string
	stop            context.CancelFunc
	watchdog        *time.Timer
	done            chan struct{}
	recordErr       error
	model           capture.TranslationModel
}

var currentCapture atomic.Pointer[captureSession]

// A prefetch explicitly started in Settings outlives the capture overlay.
var modelPrefetch capture.TranslationModel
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

func startCapture(fromMain bool) { _ = startOverlay(fromMain, false) }

func startOverlay(fromMain, picker bool) error {
	s := &captureSession{}
	if !currentCapture.CompareAndSwap(nil, s) {
		return errors.New("请先结束当前截图或录屏")
	}
	go func() {
		var restore bool
		mygo.RunOnMain(func() {
			app.hidePalette()
			restore = fromMain && app.mainWin != nil && app.mainWin.IsVisible()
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
		s.frame.Pointer = capture.Pointer(s.desktop)
		regions, handles := capture.Windows(s.desktop)
		s.frame.Windows = regions
		title, url := "WinKit 截图", "/?mode=capture"
		if picker {
			title, url = "选取弹窗", "/?mode=popup-picker"
			for _, w := range handles {
				s.popupTargets = append(s.popupTargets, popupTarget{w, management.PopupCandidate(w)})
			}
		}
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
				Title: title, URL: url, Hidden: true, Frameless: true, AlwaysOnTop: true,
				SkipTaskbar: true, DisableResize: true, DisableMaximize: true, DisableMinimize: true,
				DisableShadow: true, BackgroundColor: "#131824",
			})
			s.win = w
			sysutil.HideWindowBorder(w.NativeHandle())
			w.OnClosed(func() {
				s.outline.Close()
				s.outline = 0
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
	return nil
}

func (s *captureSession) cleanup() {
	s.model.Cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.releaseRecording()
}

func (s *captureSession) releaseRecording() {
	if s.stop != nil {
		s.watchdog.Stop()
		s.stop()
		<-s.done
	}
	if s.path != "" {
		_ = os.Remove(s.path)
	}
	s.path = ""
	s.stop = nil
	s.timeline = nil
	s.finalized = false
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
	data, _, err := decodeCapture(encoded)
	if err != nil {
		return false, err
	}
	return exportPNG(s.win, data, save)
}

func exportPNG(win *mygo.Window, data []byte, save bool) (bool, error) {
	if !save {
		return true, mygo.Clipboard.WriteImage(data)
	}
	path, err := savePath(win, "png")
	if path == "" || err != nil {
		return false, err
	}
	err = safefile.WriteBytes(path, data)
	return err == nil, err
}

func (s *captureSession) editor(bounds image.Rectangle) {
	mygo.RunOnMain(func() {
		if s.win.IsDestroyed() {
			return
		}
		s.outline.Close()
		s.outline = 0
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
	if s.format != "" {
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
		s.movable, err = capture.Controller(s.win.NativeHandle(), s.desktop, area, format == "scroll")
		if err == nil {
			s.outline = capture.ShowOutline(area)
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
		if err := s.scroll.Add(img); err != nil {
			return err
		}
		s.thumbnailHeight = 0
		s.auto = capture.AutoScroll{}
	}
	s.format = format
	return nil
}

func (CaptureService) StartRecording(ctx context.Context, fps int, cursor bool) error {
	s, err := session(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	format := s.format
	if (format != "mp4" && format != "gif") || s.stop != nil || s.win.IsDestroyed() {
		return errors.New("请先选择录制区域")
	}
	dir := recordingTempDir()
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, "recording-*."+format)
	if err != nil {
		return err
	}
	temp.Close()
	s.path = temp.Name()
	s.timeline = &capture.Timeline{}
	recording, cancel := context.WithCancel(context.Background())
	s.stop = cancel
	s.done = make(chan struct{})
	ready := make(chan error, 1)
	go func() {
		s.recordErr = capture.Record(recording, s.area, format, s.path, fps, cursor, s.timeline, ready)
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

func (CaptureService) PauseRecording(ctx context.Context, paused bool) error {
	s, err := session(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop == nil || s.finalized {
		return errors.New("未在录制")
	}
	s.timeline.Pause(paused)
	return nil
}

func (CaptureService) Reset(ctx context.Context) error {
	s, err := session(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.releaseRecording()
	s.scroll = nil
	s.format = ""
	s.editor(s.desktop)
	return nil
}

func (CaptureService) Tick(ctx context.Context, auto bool) (CaptureProgress, error) {
	s, err := session(ctx)
	if err != nil {
		return CaptureProgress{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := CaptureProgress{Movable: s.movable}
	if s.scroll != nil {
		img, err := capture.Grab(s.area)
		if err != nil {
			return p, err
		}
		if err = s.scroll.Add(img); err != nil {
			p.Hint = err.Error()
			p.StopAuto = true
		}
		p.Height = s.scroll.Image.Rect.Dy()
		if p.Height != s.thumbnailHeight {
			p.Preview, err = encodeScreen(s.scroll.Preview())
			if err != nil {
				return p, err
			}
			s.thumbnailHeight = p.Height
		}
		if !auto || p.StopAuto {
			s.auto = capture.AutoScroll{}
		} else {
			var keep bool
			p.Hint, keep = s.auto.Step(time.Now(), p.Height, func() (bool, error) {
				return s.auto.Target.Down(s.area, s.win.NativeHandle())
			})
			p.StopAuto = !keep
		}
	} else if s.stop != nil && !s.finalized {
		elapsed, paused := s.timeline.State()
		p.Elapsed, p.Paused = int(elapsed/time.Millisecond), paused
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

// Keep quick export in Go so a large stitched image never needs to take a
// round trip through WebView2. Canceling the save dialog keeps the session.
func (CaptureService) ExportScroll(ctx context.Context, save bool) (bool, error) {
	s, err := session(ctx)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	if s.scroll == nil {
		s.mu.Unlock()
		return false, errors.New("没有长截图")
	}
	s.auto = capture.AutoScroll{}
	var data bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	err = enc.Encode(&data, s.scroll.Image)
	s.mu.Unlock()
	if err != nil {
		return false, err
	}
	return exportPNG(s.win, data.Bytes(), save)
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
	s.format = ""
	s.editor(capture.BestMonitor(s.desktop, s.area))
	return data, nil
}

func (CaptureService) FinishRecording(ctx context.Context) (int, error) {
	s, err := session(ctx)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop == nil {
		return 0, errors.New("没有录制任务")
	}
	s.watchdog.Stop()
	s.stop()
	<-s.done
	if s.recordErr != nil {
		return 0, s.recordErr
	}
	s.finalized = true
	info, err := os.Stat(s.path)
	if err != nil {
		return 0, err
	}
	s.editor(capture.PreviewBounds(s.win.NativeHandle(), capture.BestMonitor(s.desktop, s.area)))
	return int(info.Size()), nil
}

// Only the capture WebView can request its own finalized clip. ServeContent
// supports seeking by byte range and never exposes a filesystem path.
func serveRecording(w http.ResponseWriter, r *http.Request) {
	s, err := session(r.Context())
	if err != nil || (r.Method != "GET" && r.Method != "HEAD") {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	if !s.finalized || r.URL.Path != "/preview."+s.format {
		s.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	f, err := capture.OpenPreview(s.path)
	s.mu.Unlock()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, r.URL.Path, time.Time{}, f)
}

func (CaptureService) SaveRecording(ctx context.Context) (bool, error) {
	s, err := session(ctx)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	ready, format := s.finalized, s.format
	s.mu.Unlock()
	if !ready {
		return false, errors.New("请先停止录制")
	}
	path, err := savePath(s.win, format)
	if err != nil || path == "" {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.finalized || s.format != format {
		return false, errors.New("录制已结束")
	}
	src, err := os.Open(s.path)
	if err != nil {
		return false, err
	}
	defer src.Close()
	err = safefile.Write(path, func(dst io.Writer) error {
		_, err := io.Copy(dst, src)
		return err
	})
	return err == nil, err
}

func (CaptureService) Recognize(ctx context.Context, encoded string) (string, error) {
	if _, err := session(ctx); err != nil {
		return "", err
	}
	return capture.Recognize(ctx, encoded, "en")
}

func (CaptureService) TranslationModel(ctx context.Context, start bool) (capture.ModelProgress, error) {
	s, err := session(ctx)
	if err != nil {
		return capture.ModelProgress{}, err
	}
	if p := modelPrefetch.Status(false); p.State == "checking" || p.State == "downloading" {
		// Wait for the background writer before verifying this session's assets.
		if start {
			s.model.Status(true)
		}
		p.Source = "后台下载 · " + p.Source
		return p, nil
	}
	return s.model.Status(start), nil
}

func (CaptureService) CancelModel(ctx context.Context) {
	if s, err := session(ctx); err == nil {
		s.model.Cancel()
	}
}

func serveModel(w http.ResponseWriter, r *http.Request) {
	s, err := session(r.Context())
	if err != nil || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	s.model.ServeHTTP(w, r)
}

func (CaptureService) CopyText(ctx context.Context, text string) error {
	if _, err := session(ctx); err != nil {
		return err
	}
	mygo.Clipboard.WriteText(text)
	return nil
}

func (CaptureService) ExtractText(ctx context.Context, encoded, lang string) (string, error) {
	if _, err := session(ctx); err != nil {
		return "", err
	}
	return capture.Recognize(ctx, encoded, lang)
}

func recordingTempDir() string { return filepath.Join(os.TempDir(), "WinKit", "Recordings") }

// An interrupted recording may still be useful. Leave it for a day and
// never clean unrelated files or follow symlinks in the temporary folder.
func cleanRecordings(dir string, before time.Time) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	list, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return
	}
	for _, entry := range list {
		name := entry.Name()
		ext := filepath.Ext(name)
		serial := strings.TrimSuffix(strings.TrimPrefix(name, "recording-"), ext)
		if !strings.HasPrefix(name, "recording-") || (ext != ".mp4" && ext != ".gif") || len(serial) == 0 || strings.Trim(serial, "0123456789") != "" {
			continue
		}
		info, err := root.Lstat(name)
		if err == nil && info.Mode().IsRegular() && info.ModTime().Before(before) {
			_ = root.Remove(name)
		}
	}
}

func (AppService) ModelDownload(action string) capture.ModelProgress {
	if action == "pause" {
		modelPrefetch.Cancel()
	}
	if action == "start" {
		return modelPrefetch.Prefetch()
	}
	p := modelPrefetch.Status(false)
	if p.State == "idle" || p.State == "ready" {
		return capture.CachedModel()
	}
	return p
}
