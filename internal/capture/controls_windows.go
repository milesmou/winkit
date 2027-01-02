package capture

import (
	"errors"
	"image"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	windowFromPoint = user.NewProc("WindowFromPoint")
	monitorFromRect = user.NewProc("MonitorFromRect")
	getMonitorDPI   = windows.NewLazySystemDLL("shcore.dll").NewProc("GetDpiForMonitor")
	ancestor        = user.NewProc("GetAncestor")
	postMessage     = user.NewProc("PostMessageW")
	registerClass   = user.NewProc("RegisterClassW")
	createWindow    = user.NewProc("CreateWindowExW")
	destroyWindow   = user.NewProc("DestroyWindow")
	createRectRgn   = gdi.NewProc("CreateRectRgn")
	combineRgn      = gdi.NewProc("CombineRgn")
	setRegion       = user.NewProc("SetWindowRgn")
)

// WheelTarget never moves the pointer or changes focus. Send a single notch to
// the child under the pointer, and never switch applications during a run.
type WheelTarget struct{ root uintptr }

func (t *WheelTarget) Down(area image.Rectangle, controller uintptr) (bool, error) {
	var pt struct{ x, y int32 }
	ok, _, _ := getPointer.Call(uintptr(unsafe.Pointer(&pt)))
	if ok == 0 {
		return false, errors.New("当前桌面不可用，已停止自动滚动")
	}
	if !image.Pt(int(pt.x), int(pt.y)).In(area) {
		return false, nil
	}
	point := uintptr(uint32(pt.x)) | uintptr(uint32(pt.y))<<32
	window, _, _ := windowFromPoint.Call(point)
	root, _, _ := ancestor.Call(window, 2) // GA_ROOT
	if window == 0 || root == 0 || root == controller {
		return false, nil
	}
	var name [128]uint16
	if _, err := windows.GetClassName(windows.HWND(root), &name[0], int32(len(name))); err != nil {
		return false, errors.New("滚动窗口已关闭")
	}
	switch windows.UTF16ToString(name[:]) {
	case "LockScreenBackstopFrame", "LockScreenControllerProxyWindow", "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "Progman", "WorkerW":
		return false, errors.New("请在可滚动的应用窗口内启动自动滚动")
	}
	if t.root != 0 && t.root != root {
		return false, errors.New("滚动窗口已切换，已停止自动滚动")
	}
	t.root = root
	const wmMouseWheel = 0x020A
	pos := uintptr(uint16(pt.x)) | uintptr(uint16(pt.y))<<16
	ok, _, _ = postMessage.Call(window, wmMouseWheel, (65536-120)<<16, pos)
	if ok == 0 {
		return false, errors.New("无法自动滚动此窗口，请手动滚动")
	}
	return true, nil
}

// A hollow, non-activating top-level window marks the exact selection.
// Only the two pixels OUTSIDE the image are painted, never its contents.
type Outline uintptr
type windowClass struct {
	style                         uint32
	proc                          uintptr
	classExtra, windowExtra       int32
	instance, icon, cursor, brush uintptr
	menu, name                    *uint16
}

var outlineClass = sync.OnceValue(func() windowClass {
	var mod windows.Handle
	if windows.GetModuleHandleEx(windows.GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, nil, &mod) != nil {
		return windowClass{}
	}
	name, _ := windows.UTF16PtrFromString("WinKitSelectionOutline")
	brush, _, _ := gdi.NewProc("CreateSolidBrush").Call(0xff913c)
	cls := windowClass{proc: user.NewProc("DefWindowProcW").Addr(), instance: uintptr(mod), brush: brush, name: name}
	if atom, _, _ := registerClass.Call(uintptr(unsafe.Pointer(&cls))); atom == 0 {
		deleteObject.Call(brush)
		return windowClass{}
	}
	return cls
})

func ShowOutline(area image.Rectangle) Outline {
	cls := outlineClass()
	if cls.name == nil {
		return 0
	}
	outer := area.Inset(-2)
	w, h := uintptr(outer.Dx()), uintptr(outer.Dy())
	const noActivateTool = 0x08000000 | 0x80 | 0x20 | 0x8 // NOACTIVATE, TOOLWINDOW, TRANSPARENT, TOPMOST
	hwnd, _, _ := createWindow.Call(noActivateTool, uintptr(unsafe.Pointer(cls.name)), 0, 0x80000000,
		uintptr(outer.Min.X), uintptr(outer.Min.Y), w, h, 0, 0, cls.instance, 0)
	if hwnd == 0 {
		return 0
	}
	outside, _, _ := createRectRgn.Call(0, 0, w, h)
	inside, _, _ := createRectRgn.Call(2, 2, w-2, h-2)
	defer deleteObject.Call(inside)
	combined, _, _ := combineRgn.Call(outside, outside, inside, 4) // RGN_DIFF
	if combined != 0 {
		if set, _, _ := setRegion.Call(hwnd, outside, 1); set != 0 {
			user.NewProc("ShowWindow").Call(hwnd, 4) // SW_SHOWNOACTIVATE
			return Outline(hwnd)
		}
	}
	deleteObject.Call(outside)
	destroyWindow.Call(hwnd)
	return 0
}

func (line Outline) Close() {
	if line != 0 {
		destroyWindow.Call(uintptr(line))
	}
}

func PreviewBounds(hwnd uintptr, monitor image.Rectangle) image.Rectangle {
	return previewRect(monitor, targetDPI(hwnd, monitor))
}

func previewRect(monitor image.Rectangle, dpi int) image.Rectangle {
	w, h := min(monitor.Dx(), 820*dpi/96), min(monitor.Dy(), 580*dpi/96)
	return image.Rect(0, 0, w, h).Add(monitor.Min).Add(image.Pt((monitor.Dx()-w)/2, (monitor.Dy()-h)/2))
}

// The full desktop overlay can have a different DPI from the monitor
// containing the selection. Size the controls for their destination first.
func targetDPI(hwnd uintptr, monitor image.Rectangle) int {
	if getMonitorDPI.Find() == nil {
		rect := windows.Rect{Left: int32(monitor.Min.X), Top: int32(monitor.Min.Y), Right: int32(monitor.Max.X), Bottom: int32(monitor.Max.Y)}
		h, _, _ := monitorFromRect.Call(uintptr(unsafe.Pointer(&rect)), 2)
		if h != 0 {
			var x, y uint32
			if result, _, _ := getMonitorDPI.Call(h, 0, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y))); result == 0 && x != 0 {
				return int(x)
			}
		}
	}
	if getDPI.Find() == nil {
		if v, _, _ := getDPI.Call(hwnd); v > 0 {
			return int(v)
		}
	}
	return 96
}
