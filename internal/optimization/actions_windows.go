package optimization

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var (
	shell         = windows.NewLazySystemDLL("shell32.dll")
	user          = windows.NewLazySystemDLL("user32.dll")
	appBarMessage = shell.NewProc("SHAppBarMessage")
	findWindow    = user.NewProc("FindWindowW")
	postMessage   = user.NewProc("PostMessageW")
	sendTimeout   = user.NewProc("SendMessageTimeoutW")
	changeNotify  = shell.NewProc("SHChangeNotify")
	emptyBin      = shell.NewProc("SHEmptyRecycleBinW")
)

type appBarData struct {
	size           uint32
	hwnd           uintptr
	callback, edge uint32
	rect           windows.Rect
	param          uintptr
}

func trayWindow() uintptr {
	class, _ := windows.UTF16PtrFromString("Shell_TrayWnd")
	hwnd, _, _ := findWindow.Call(uintptr(unsafe.Pointer(class)), 0)
	return hwnd
}

func taskbarState() (appBarData, error) {
	data := appBarData{hwnd: trayWindow()}
	if data.hwnd == 0 {
		return data, errors.New("未找到任务栏")
	}
	data.size = uint32(unsafe.Sizeof(data))
	data.param, _, _ = appBarMessage.Call(4, uintptr(unsafe.Pointer(&data))) // ABM_GETSTATE
	return data, nil
}

func (machine) autoHide() (bool, error) {
	data, err := taskbarState()
	return data.param&1 != 0, err
}

func (m machine) setAutoHide(hide bool) error {
	data, err := taskbarState()
	if err != nil {
		return err
	}
	if hide {
		data.param |= 1
	} else {
		data.param &^= 1
	}
	appBarMessage.Call(10, uintptr(unsafe.Pointer(&data))) // ABM_SETSTATE
	on, err := m.autoHide()
	if err != nil || hide != on {
		return errors.New("任务栏未接受自动隐藏设置，请在任务栏设置中检查")
	}
	return nil
}

func notifyExplorer() {
	// Bound the notification to the shell. A hung third-party window must not block settings.
	if hwnd := trayWindow(); hwnd != 0 {
		area, _ := windows.UTF16PtrFromString("TraySettings")
		sendTimeout.Call(hwnd, 0x1a, 0, uintptr(unsafe.Pointer(area)), 2, 500, 0)
	}
	changeNotify.Call(0x08000000, 0x1000, 0, 0) // SHCNE_ASSOCCHANGED, SHCNF_FLUSHNOWAIT
}

func startProgram(path string, args ...string) error {
	cmd := exec.Command(path, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func restartExplorer() error {
	dir, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return err
	}
	tray := trayWindow()
	if tray != 0 {
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(windows.HWND(tray), &pid); err != nil {
			return err
		}
		proc, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
		if err != nil {
			return err
		}
		defer windows.CloseHandle(proc)
		// Ask the shell in this session to exit gracefully. Never kill other Explorer processes.
		if ok, _, _ := postMessage.Call(tray, 0x5b4, 0, 0); ok == 0 {
			return errors.New("无法请求资源管理器退出")
		}
		result, err := windows.WaitForSingleObject(proc, 8000)
		if err != nil || result != windows.WAIT_OBJECT_0 {
			if trayWindow() != 0 {
				return errors.New("资源管理器仍在运行，请先完成文件操作")
			}
		}
	}
	if trayWindow() == 0 {
		if err := startProgram(filepath.Join(dir, "explorer.exe")); err != nil {
			return err
		}
	}
	for i := 0; i < 60; i++ {
		if trayWindow() != 0 {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("未检测到任务栏，请在任务管理器中运行 explorer.exe")
}

// Action IDs map to fixed Windows entry points. Never launch a client-supplied path.
func ExplorerAction(id string) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	launch := func(file string, args ...string) error { return startProgram(filepath.Join(dir, file), args...) }
	switch id {
	case "settings":
		return mygo.Shell.OpenExternal("ms-settings:")
	case "taskbar":
		return mygo.Shell.OpenExternal("ms-settings:taskbar")
	case "folders":
		return launch("control.exe", "folders")
	case "control":
		return launch("control.exe")
	case "programs":
		return launch("control.exe", "appwiz.cpl")
	case "computer":
		return launch("mmc.exe", filepath.Join(dir, "compmgmt.msc"))
	case "network":
		return launch("control.exe", "ncpa.cpl")
	case "power":
		return launch("control.exe", "powercfg.cpl")
	case "devices":
		return launch("mmc.exe", filepath.Join(dir, "devmgmt.msc"))
	case "osk":
		return mygo.Shell.OpenPath(filepath.Join(dir, "osk.exe"))
	case "disks":
		return launch("mmc.exe", filepath.Join(dir, "diskmgmt.msc"))
	case "allTasks":
		root, err := windows.GetSystemWindowsDirectory()
		if err != nil {
			return err
		}
		return startProgram(filepath.Join(root, "explorer.exe"), "shell:::{ED7BA470-8E54-465E-825C-99712043E01C}")
	case "performance":
		return launch("SystemPropertiesPerformance.exe")
	case "desktop":
		return launch("control.exe", "desk.cpl,,0")
	case "icons":
		notifyExplorer()
		return launch("ie4uinit.exe", "-show")
	case "restart":
		result, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type: mygo.MessageWarning, Message: "重启文件资源管理器？",
			Detail: "资源管理器窗口将关闭，桌面和任务栏会短暂消失。请先完成文件复制或移动。", Buttons: []string{"取消", "重启资源管理器"}, CancelButton: 0, DestructiveButtons: []int{1},
		})
		if err != nil || result.Button != 1 {
			return err
		}
		return restartExplorer()
	case "empty":
		result, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type: mygo.MessageWarning, Message: "清空回收站？",
			Detail: "将永久删除回收站中的所有文件，无法撤销。", Buttons: []string{"取消", "清空回收站"}, CancelButton: 0, DestructiveButtons: []int{1},
		})
		if err != nil || result.Button != 1 {
			return err
		}
		// We already confirmed with the user. Retain the system progress UI.
		code, _, _ := emptyBin.Call(0, 0, 1)
		if code != 0 && code != 0x8000FFFF && code != 0x800704C7 {
			return fmt.Errorf("清空回收站失败 (0x%x)", code)
		}
		return nil
	}
	return errors.New("未知的系统操作")
}
