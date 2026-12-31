package capture

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestMP4(t *testing.T) {
	if createWriter.Find() != nil {
		t.Skip("no Windows Media Foundation")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	path := filepath.Join(t.TempDir(), "测试.mp4")
	w, err := newMP4(path, 322, 240, 20)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 322, 240))
	draw.Draw(img, image.Rect(0, 0, 322, 120), image.NewUniform(color.RGBA{255, 0, 0, 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 120, 322, 240), image.NewUniform(color.RGBA{0, 0, 255, 255}), image.Point{}, draw.Src)
	for i := range 20 {
		if err := w.write(img, time.Duration(i)*50*time.Millisecond, 50*time.Millisecond); err != nil {
			w.close()
			t.Fatal(err)
		}
	}
	if err := w.close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(data, []byte("avc1")) || !bytes.Contains(data, []byte("mdat")) || !bytes.Contains(data, []byte("moov")) {
		t.Fatalf("invalid MP4 (%d bytes): %v", len(data), err)
	}
}

func TestGIFStream(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "*.gif")
	if err != nil {
		t.Fatal(err)
	}
	g := &gifWriter{file: file}
	for _, c := range []color.Color{color.White, color.Black, color.White} {
		img := image.NewRGBA(image.Rect(0, 0, 160, 90))
		draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		if err := g.write(img, 0, 100*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	if err = g.close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	movie, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(movie.Image) != 3 || movie.Delay[1] != 10 || movie.LoopCount != 0 || bytes.Equal(movie.Image[0].Pix, movie.Image[1].Pix) {
		t.Fatal("wrong frames or timing")
	}
}

func TestScroll(t *testing.T) {
	const w, h = 400, 310
	page := image.NewRGBA(image.Rect(0, 0, w, 2000))
	var seed uint32 = 27
	for i := range page.Pix {
		seed = seed*1664525 + 1013904223
		page.Pix[i] = byte(seed >> 24)
	}
	view := func(y int) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Bounds(), page, image.Pt(0, y), draw.Src)
		draw.Draw(img, image.Rect(0, 0, w, 35), image.White, image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(0, h-24, w, h), image.Black, image.Point{}, draw.Src)
		return img
	}
	var s Scroll
	for _, y := range []int{0, 0, 5, 40, 127, 235, 415} {
		if err := s.Add(view(y)); err != nil {
			t.Fatal(y, err)
		}
		if s.Image.Rect.Dy() != h+y {
			t.Fatalf("scroll by %d produced height %d", y, s.Image.Rect.Dy())
		}
		if !bytes.Equal(s.Image.Pix[35*w*4:(y+h-24)*w*4], page.Pix[35*w*4:(y+h-24)*w*4]) {
			t.Fatal("seam mismatch")
		}
	}
	if s.Add(view(1400)) != ErrOverlap || s.Add(view(320)) != ErrOverlap {
		t.Fatal("accepted unrelated or backwards frame")
	}
	if err := s.Add(view(445)); err != nil {
		t.Fatal("did not recover", err)
	}
}
