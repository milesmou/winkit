package capture

import (
	"errors"
	"image"
	"time"
)

// Scroll keeps a single contiguous output and the last accepted viewport.
// Only downward movement is accepted. Never guess when frames lose overlap.
type Scroll struct {
	Image *image.RGBA
	last  *image.RGBA
}

var (
	ErrOverlap = errors.New("未对齐，请往回滚一点再慢慢向下滚动")
	ErrLimit   = errors.New("已达长图上限，请完成截图")
)

func (s *Scroll) Add(next *image.RGBA) error {
	if s.last == nil {
		s.Image, s.last = next, next
		return nil
	}
	if next.Rect != s.last.Rect {
		return ErrOverlap
	}
	dy := displacement(s.last, next)
	if dy < 0 {
		return ErrOverlap
	}
	if dy == 0 {
		return nil
	}
	h := next.Rect.Dy()
	height := s.Image.Rect.Dy() + dy
	if height > 30000 || height*next.Stride > 128<<20 {
		return ErrLimit
	}
	// Cut through the middle of the overlap, avoiding sticky headers and
	// footers. The old footer is replaced by the new one, never repeated.
	start := (h - dy) / 2
	cut := (height - h + start) * next.Stride
	s.Image = &image.RGBA{
		Pix:    append(s.Image.Pix[:cut], next.Pix[start*next.Stride:]...),
		Stride: next.Stride, Rect: image.Rect(0, 0, next.Rect.Dx(), height),
	}
	s.last = next
	return nil
}

// Compare only rows that changed at the same screen position. This keeps
// static margins, solid backgrounds and fixed toolbars from winning a match.
func displacement(a, b *image.RGBA) int {
	w, h := a.Rect.Dx(), a.Rect.Dy()
	step := max(1, w/64)
	diff := func(oldY, newY int) int {
		i, j := oldY*a.Stride, newY*b.Stride
		bad := 0
		for x := step / 2; x < w; x += step {
			p, q := a.Pix[i+x*4:][:3], b.Pix[j+x*4:][:3]
			// Minor color variation during smooth scrolling is harmless.
			if uint(int(p[0])-int(q[0])+12) > 24 || uint(int(p[1])-int(q[1])+12) > 24 || uint(int(p[2])-int(q[2])+12) > 24 {
				bad++
			}
		}
		return bad
	}
	type sample struct{ y, change int }
	rows := make([]sample, 0, 160)
	for y := h / 24; y < h-h/24; y += max(1, h/160) {
		if change := diff(y, y); change > 0 {
			rows = append(rows, sample{y, change})
		}
	}
	if len(rows) < 4 {
		return 0
	}
	best, score := -1, 0
	for delta := 1; delta <= h*3/4; delta++ {
		hits, tested, gain := 0, 0, 0
		for _, row := range rows {
			if row.y+delta >= h-h/24 {
				break
			}
			tested++
			err := diff(row.y+delta, row.y)
			if err*3 <= row.change {
				hits++
				gain += min(row.change-err, 10)
			}
		}
		if hits >= 4 && hits*100 >= tested*65 && gain > score {
			best, score = delta, gain
		}
	}
	return best
}

// Preview downsamples the whole stitched image without allocating another
// full-size bitmap. Keep the aspect ratio even as the strip grows.
func (s *Scroll) Preview() *image.RGBA {
	src := s.Image
	w, h := src.Rect.Dx(), src.Rect.Dy()
	factor := max(1, float64(w)/414, float64(h)/448)
	thumb := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(w)/factor)), max(1, int(float64(h)/factor))))
	for y := 0; y < thumb.Rect.Dy(); y++ {
		row := y * h / thumb.Rect.Dy()
		for x := 0; x < thumb.Rect.Dx(); x++ {
			thumb.SetRGBA(x, y, src.RGBAAt(x*w/thumb.Rect.Dx(), row))
		}
	}
	return thumb
}

// Step waits for the previous scroll to settle. Stop when repeated notches
// add no content, or the images cannot be safely aligned.
type AutoScroll struct {
	next            time.Time
	height, stalled int
	Target          WheelTarget
}

func (a *AutoScroll) Step(now time.Time, height int, send func() (bool, error)) (string, bool) {
	if now.Before(a.next) {
		return "", true
	}
	if a.height == height && a.stalled >= 3 {
		return "页面未移动，已停止自动滚动", false
	}
	sent, err := send()
	if err != nil {
		return err.Error(), false
	}
	if !sent {
		return "移入选区滚动，移出暂停", true
	}
	if height == a.height {
		a.stalled++
	} else {
		a.stalled = 0
	}
	a.height = height
	a.next = now.Add(420 * time.Millisecond)
	return "", true
}
