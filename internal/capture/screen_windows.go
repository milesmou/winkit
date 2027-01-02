// Package capture freezes the Windows virtual desktop in physical pixels.
package capture

import (
	"errors"
	"image"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user          = windows.NewLazySystemDLL("user32.dll")
	gdi           = windows.NewLazySystemDLL("gdi32.dll")
	getDC         = user.NewProc("GetDC")
	releaseDC     = user.NewProc("ReleaseDC")
	getMetric     = user.NewProc("GetSystemMetrics")
	setWindowPos  = user.NewProc("SetWindowPos")
	createDC      = gdi.NewProc("CreateCompatibleDC")
	deleteDC      = gdi.NewProc("DeleteDC")
	createDIB     = gdi.NewProc("CreateDIBSection")
	selectObject  = gdi.NewProc("SelectObject")
	deleteObject  = gdi.NewProc("DeleteObject")
	bitBlt        = gdi.NewProc("BitBlt")
	flush         = gdi.NewProc("GdiFlush")
	dwmFlush      = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmFlush")
	isIconic      = user.NewProc("IsIconic")
	getWindowRect = user.NewProc("GetWindowRect")
	enumWindow    = syscall.NewCallback(collectWindow)
	enumMonitor   = syscall.NewCallback(collectMonitor)
	enumDisplays  = user.NewProc("EnumDisplayMonitors")
	getPointer    = user.NewProc("GetCursorPos")
	getCursor     = user.NewProc("GetCursorInfo")
	getIcon       = user.NewProc("GetIconInfo")
	drawIcon      = user.NewProc("DrawIconEx")
	getDPI        = user.NewProc("GetDpiForWindow")
	setAffinity   = user.NewProc("SetWindowDisplayAffinity")
)

type windowList struct {
	desktop image.Rectangle
	regions []Region
	handles []windows.HWND
}

// Monitors uses the same physical pixel space as the captured frame.
// Put the screen under the pointer first for the initial instruction.
func Monitors(desktop image.Rectangle) []Region {
	list := windowList{desktop: desktop}
	enumDisplays.Call(0, 0, enumMonitor, uintptr(unsafe.Pointer(&list)))
	if len(list.regions) == 0 {
		return []Region{{0, 0, desktop.Dx(), desktop.Dy()}}
	}
	var pt struct{ X, Y int32 }
	getPointer.Call(uintptr(unsafe.Pointer(&pt)))
	cursor := image.Pt(int(pt.X), int(pt.Y)).Sub(desktop.Min)
	for i, r := range list.regions {
		if cursor.In(r.Rect()) {
			list.regions[0], list.regions[i] = r, list.regions[0]
			break
		}
	}
	return list.regions
}

func collectMonitor(_, _ uintptr, rect *windows.Rect, list *windowList) uintptr {
	r := image.Rect(int(rect.Left), int(rect.Top), int(rect.Right), int(rect.Bottom)).Sub(list.desktop.Min)
	list.regions = append(list.regions, Region{r.Min.X, r.Min.Y, r.Dx(), r.Dy()})
	return 1
}

func BestMonitor(desktop, area image.Rectangle) image.Rectangle {
	best := desktop
	size := 0
	for _, m := range Monitors(desktop) {
		screen := m.Rect().Add(desktop.Min)
		r := screen.Intersect(area)
		if n := r.Dx() * r.Dy(); n > size {
			best = screen
			size = n
		}
	}
	return best
}

type CursorPoint struct {
	X int `json:"x"`
	Y int `json:"y"`
}

func Pointer(desktop image.Rectangle) CursorPoint {
	var pt struct{ X, Y int32 }
	if ok, _, _ := getPointer.Call(uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return CursorPoint{-1, -1}
	}
	return CursorPoint{int(pt.X) - desktop.Min.X, int(pt.Y) - desktop.Min.Y}
}

// Windows returns visible top-level windows in front-to-back order.
func Windows(desktop image.Rectangle) ([]Region, []windows.HWND) {
	list := windowList{desktop: desktop, regions: []Region{}}
	_ = windows.EnumWindows(enumWindow, unsafe.Pointer(&list))
	return list.regions, list.handles
}

func collectWindow(hwnd windows.HWND, list *windowList) uintptr {
	if !windows.IsWindowVisible(hwnd) || hwnd == windows.GetShellWindow() {
		return 1
	}
	if minimized, _, _ := isIconic.Call(uintptr(hwnd)); minimized != 0 {
		return 1
	}
	var class [128]uint16
	_, _ = windows.GetClassName(hwnd, &class[0], int32(len(class)))
	switch windows.UTF16ToString(class[:]) {
	case "Progman", "WorkerW", "tooltips_class32", "SysShadow", "IME", "MSCTFIME UI":
		return 1
	}
	var cloaked uint32
	_ = windows.DwmGetWindowAttribute(hwnd, windows.DWMWA_CLOAKED, unsafe.Pointer(&cloaked), 4)
	var rect windows.Rect
	if cloaked != 0 {
		return 1
	}
	if windows.DwmGetWindowAttribute(hwnd, windows.DWMWA_EXTENDED_FRAME_BOUNDS, unsafe.Pointer(&rect), uint32(unsafe.Sizeof(rect))) != nil {
		if ok, _, _ := getWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&rect))); ok == 0 {
			return 1
		}
	}
	r := image.Rect(int(rect.Left), int(rect.Top), int(rect.Right), int(rect.Bottom)).Intersect(list.desktop).Sub(list.desktop.Min)
	if r.Dx() >= 24 && r.Dy() >= 24 {
		list.handles = append(list.handles, hwnd)
		list.regions = append(list.regions, Region{r.Min.X, r.Min.Y, r.Dx(), r.Dy()})
	}
	return 1
}

// Region is relative to the virtual desktop's top-left, even on monitors
// with negative Windows coordinates.
type Region struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

func (r Region) Rect() image.Rectangle {
	return image.Rectangle{Min: image.Pt(r.X, r.Y), Max: image.Pt(r.X+r.W, r.Y+r.H)}
}

func metric(id uintptr) int {
	v, _, _ := getMetric.Call(id)
	return int(int32(v))
}

func Desktop() image.Rectangle {
	x, y := metric(76), metric(77) // SM_XVIRTUALSCREEN, SM_YVIRTUALSCREEN
	return image.Rect(x, y, x+metric(78), y+metric(79))
}

// Position the frameless window without converting the virtual desktop to DIPs.
func Place(hwnd uintptr, bounds image.Rectangle) error {
	const noActivate = 0x10
	// A cross-monitor WM_DPICHANGED may apply a suggested, scaled rectangle
	// during the first move. Reassert the physical pixels once at the new DPI.
	for attempt := 0; attempt < 2; attempt++ {
		ok, _, err := setWindowPos.Call(hwnd, ^uintptr(0), uintptr(bounds.Min.X), uintptr(bounds.Min.Y),
			uintptr(bounds.Dx()), uintptr(bounds.Dy()), noActivate)
		if ok == 0 {
			return err
		}
		var r windows.Rect
		if ok, _, err := getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
			return err
		}
		if image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)) == bounds {
			return nil
		}
	}
	return errors.New("截图窗口与屏幕尺寸不一致，请重试")
}

type bitmapInfoHeader struct {
	Size                                                        uint32
	Width, Height                                               int32
	Planes, Bits                                                uint16
	Compression, ImageSize, XPixels, YPixels, Colors, Important uint32
}

// Grab copies a single frame. The returned pixels own no Windows handles.
func Grab(bounds image.Rectangle) (*image.RGBA, error) {
	return grab(bounds, false)
}

func grab(bounds image.Rectangle, cursor bool) (*image.RGBA, error) {
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 || w > 32767 || h > 32767 || w*h > 64<<20 {
		return nil, errors.New("屏幕尺寸超出截图范围")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dwmFlush.Call()
	screen, _, _ := getDC.Call(0)
	if screen == 0 {
		return nil, errors.New("无法访问当前桌面")
	}
	defer releaseDC.Call(0, screen)
	mem, _, _ := createDC.Call(screen)
	if mem == 0 {
		return nil, errors.New("无法创建截图设备")
	}
	defer deleteDC.Call(mem)
	header := bitmapInfoHeader{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, Bits: 32}
	var pixels *byte
	bmp, _, _ := createDIB.Call(screen, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if bmp == 0 {
		return nil, errors.New("无法创建截图位图")
	}
	defer deleteObject.Call(bmp)
	old, _, _ := selectObject.Call(mem, bmp)
	if old == 0 {
		return nil, errors.New("无法选择截图位图")
	}
	defer selectObject.Call(mem, old)
	const srcCopyWithLayers = 0x00CC0020 | 0x40000000
	ok, _, _ := bitBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), screen,
		uintptr(bounds.Min.X), uintptr(bounds.Min.Y), srcCopyWithLayers)
	if ok == 0 {
		return nil, errors.New("读取屏幕失败")
	}
	if cursor {
		drawCursor(mem, bounds.Min)
	}
	flush.Call()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	src := unsafe.Slice(pixels, len(img.Pix))
	for i := 0; i < len(src); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = src[i+2], src[i+1], src[i], 255
	}
	return img, nil
}

func drawCursor(dc uintptr, origin image.Point) {
	var c struct {
		size, flags uint32
		handle      uintptr
		x, y        int32
	}
	c.size = uint32(unsafe.Sizeof(c))
	ok, _, _ := getCursor.Call(uintptr(unsafe.Pointer(&c)))
	if ok == 0 || c.flags&1 == 0 {
		return
	}
	var info struct {
		icon, x, y  uint32
		mask, color uintptr
	}
	ok, _, _ = getIcon.Call(c.handle, uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return
	}
	defer deleteObject.Call(info.mask)
	if info.color != 0 {
		defer deleteObject.Call(info.color)
	}
	drawIcon.Call(dc, uintptr(int(c.x)-origin.X-int(info.x)), uintptr(int(c.y)-origin.Y-int(info.y)), c.handle, 0, 0, 0, 0, 3)
}

// Keep controls outside the selected area whenever possible. For full-screen
// recording Windows 10 2004+ can exclude the controller from desktop captures.
func Controller(hwnd uintptr, desktop, area image.Rectangle, scroll bool) (bool, error) {
	protected := false
	if windows.RtlGetVersion().BuildNumber >= 19041 {
		ok, _, _ := setAffinity.Call(hwnd, 0x11)
		protected = ok != 0
	}
	desktop = BestMonitor(desktop, area)
	dpi := targetDPI(hwnd, desktop)
	width, height := 456, 64
	if scroll {
		width, height = 250, 416
	}
	w, h := min(desktop.Dx(), width*dpi/96), min(desktop.Dy(), height*dpi/96)
	x := max(desktop.Min.X, min(area.Max.X-w, desktop.Max.X-w))
	y := max(desktop.Min.Y, min(area.Min.Y, desktop.Max.Y-h))
	beside := []image.Point{{area.Max.X + 10, y}, {area.Min.X - w - 10, y}}
	below := []image.Point{{x, area.Max.Y + 10}, {x, area.Min.Y - h - 10}}
	if !scroll {
		beside, below = below, beside
	}
	for _, p := range append(beside, below...) {
		r := image.Rect(p.X, p.Y, p.X+w, p.Y+h)
		if r.In(desktop) {
			return protected, Place(hwnd, r)
		}
	}
	if protected {
		return true, Place(hwnd, image.Rect(x, y, x+w, y+h))
	}
	return false, errors.New("请在选区旁留出控制条空间后重试")
}
