package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
	"winkit/internal/config"
)

func promote(list []string, id string, limit int) []string {
	list = slices.DeleteFunc(list, func(v string) bool { return v == id })
	return append([]string{id}, list[:min(len(list), limit-1)]...)
}

func (PaletteService) AppAction(id, action string) error {
	a, ok := app.paletteEngine.App(id)
	if !ok {
		return errors.New("找不到此应用，请刷新后再试")
	}
	switch action {
	case "pin", "unpin", "forget":
		_, err := app.store.Update(func(s *config.Settings) {
			switch action {
			case "pin":
				s.PinnedApps = promote(s.PinnedApps, id, 32)
			case "unpin":
				s.PinnedApps = slices.DeleteFunc(s.PinnedApps, func(v string) bool { return v == id })
			case "forget":
				s.RecentApps = slices.DeleteFunc(s.RecentApps, func(v string) bool { return v == id })
			}
		})
		return err
	}
	a.Path = appFile(a.Path)
	if a.Path == "" {
		return errors.New("此应用没有可用的文件路径")
	}
	switch action {
	case "copy":
		mygo.Clipboard.WriteText(a.Path)
		return nil
	case "reveal":
		app.hidePalette()
		mygo.Shell.ShowItemInFolder(a.Path)
		return nil
	case "admin":
		if !strings.EqualFold(filepath.Ext(a.Path), ".exe") {
			return errors.New("仅支持本地可执行文件")
		}
		verb, _ := windows.UTF16PtrFromString("runas")
		file, err := windows.UTF16PtrFromString(a.Path)
		if err != nil {
			return err
		}
		dir, _ := windows.UTF16PtrFromString(filepath.Dir(a.Path))
		return windows.ShellExecute(0, verb, file, nil, dir, windows.SW_SHOWNORMAL)
	}
	return errors.New("未知操作")
}
func (AppService) ClearRecentApps() error {
	_, err := app.store.Update(func(s *config.Settings) { s.RecentApps = nil })
	return err
}

// InstalledApps returns shell:AppsFolder IDs even for desktop apps. Ask the
// shell for the target only on right click; never guess it from the label.
var createItem = windows.NewLazySystemDLL("shell32.dll").NewProc("SHCreateItemFromParsingName")

func shellTarget(path string) string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(1) {
		return ""
	}
	defer windows.CoUninitialize()
	raw, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	iid, _ := windows.GUIDFromString("{7e9fb0d3-919f-4307-ab2e-9b1860310c93}") // IShellItem2
	var item *struct{ vtable *[18]uintptr }
	hr, _, _ := createItem.Call(uintptr(unsafe.Pointer(raw)), 0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&item)))
	if int32(hr) < 0 || item == nil {
		return ""
	}
	defer syscall.SyscallN(item.vtable[2], uintptr(unsafe.Pointer(item)))
	format, _ := windows.GUIDFromString("{b9b4b3fc-2b51-4a42-b5d8-324146afcf25}")
	key := struct {
		format windows.GUID
		pid    uint32
	}{format, 2} // PKEY_Link_TargetParsingPath
	var target *uint16
	hr, _, _ = syscall.SyscallN(item.vtable[17], uintptr(unsafe.Pointer(item)), uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&target)))
	if int32(hr) < 0 || target == nil {
		hr, _, _ = syscall.SyscallN(item.vtable[5], uintptr(unsafe.Pointer(item)), 0x80058000, uintptr(unsafe.Pointer(&target))) // SIGDN_FILESYSPATH
		if int32(hr) < 0 || target == nil {
			return ""
		}
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(target))
	return windows.UTF16PtrToString(target)
}

func appFile(path string) string {
	if strings.HasPrefix(strings.ToLower(path), `shell:appsfolder\`) {
		path = shellTarget(path)
	}
	if !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 {
		return ""
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return path
}

func (PaletteService) LocalTarget(id string) string {
	if a, ok := app.paletteEngine.App(id); ok {
		return appFile(a.Path)
	}
	return ""
}
