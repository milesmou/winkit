package sysutil

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// HideWindowBorder keeps DWM's native corner clip and shadow without its
// translucent one-pixel outline. Older systems ignore the unsupported attribute.
func HideWindowBorder(handle uintptr) {
	const dwmColorNone = 0xfffffffe
	color := uint32(dwmColorNone)
	_ = windows.DwmSetWindowAttribute(windows.HWND(handle), windows.DWMWA_BORDER_COLOR, unsafe.Pointer(&color), uint32(unsafe.Sizeof(color)))
}
