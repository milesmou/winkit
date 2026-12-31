package capture

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/color/palette"
	"image/gif"
	"os"
	"runtime"
	"sync"
	"time"
)

type encoder interface {
	write(*image.RGBA, time.Duration, time.Duration) error
	close() error
}

// Map 5 bits per channel to the nearest Plan9 palette entry once, rather
// than scanning all 256 entries for every pixel of every frame.
var colorIndex = sync.OnceValue(func() *[32768]byte {
	var lut [32768]byte
	for i := range lut {
		lut[i] = byte(color.Palette(palette.Plan9).Index(color.RGBA{byte(i>>10)*8 + 4, byte(i>>5&31)*8 + 4, byte(i&31)*8 + 4, 255}))
	}
	return &lut
})

type gifWriter struct {
	file    *os.File
	started bool
	buf     bytes.Buffer
}

func (g *gifWriter) write(frame *image.RGBA, _ time.Duration, duration time.Duration) error {
	img := image.NewPaletted(frame.Bounds(), palette.Plan9)
	lut := colorIndex()
	for i := range img.Pix {
		px := frame.Pix[i*4:][:3]
		img.Pix[i] = lut[int(px[0]>>3)<<10|int(px[1]>>3)<<5|int(px[2]>>3)]
	}
	g.buf.Reset()
	delay := max(1, int(duration.Round(10*time.Millisecond)/(10*time.Millisecond)))
	if err := gif.EncodeAll(&g.buf, &gif.GIF{Image: []*image.Paletted{img}, Delay: []int{delay}}); err != nil {
		return err
	}
	// Each encoded frame uses a local color table. Keep one 13-byte GIF89a
	// header and one trailer for the whole stream, with unlimited looping.
	data := g.buf.Bytes()
	if !g.started {
		if _, err := g.file.Write(data[:13]); err != nil {
			return err
		}
		if _, err := g.file.WriteString("\x21\xff\x0bNETSCAPE2.0\x03\x01\x00\x00\x00"); err != nil {
			return err
		}
		g.started = true
	}
	_, err := g.file.Write(data[13 : len(data)-1])
	return err
}

func (g *gifWriter) close() error {
	_, err := g.file.WriteString("\x3b")
	return errors.Join(err, g.file.Close())
}

// Record streams frames directly to disk and uses elapsed time for dropped
// frames. A stop request still finalizes the file before returning.
func Record(ctx context.Context, area image.Rectangle, format, path string, ready chan<- error) (err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var enc encoder
	fps := 20
	switch format {
	case "mp4":
		enc, err = newMP4(path, area.Dx(), area.Dy(), fps)
	case "gif":
		fps = 10
		var file *os.File
		file, err = os.Create(path)
		enc = &gifWriter{file: file}
	default:
		err = errors.New("不支持此录制格式")
	}
	if err != nil {
		ready <- err
		return err
	}
	defer func() { err = errors.Join(err, enc.close()) }()
	frame, err := grab(area, true)
	ready <- err
	if err != nil {
		return err
	}
	period := time.Second / time.Duration(fps)
	timer := time.NewTicker(period)
	defer timer.Stop()
	begin := time.Now()
	var stamp time.Duration
	for {
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		elapsed := time.Since(begin)
		if err := enc.write(frame, stamp, max(elapsed-stamp, time.Millisecond)); err != nil {
			return err
		}
		if ctx.Err() != nil {
			return nil
		}
		stamp = elapsed
		frame, err = grab(area, true)
		if err != nil {
			return err
		}
	}
}
