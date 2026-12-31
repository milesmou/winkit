//go:build windows

package palette

import (
	"fmt"
	"os/exec"
	"syscall"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	shell32              = windows.NewLazySystemDLL("shell32.dll")
	powrprof             = windows.NewLazySystemDLL("powrprof.dll")
	procLockWorkStation  = user32.NewProc("LockWorkStation")
	procEmptyRecycleBinW = shell32.NewProc("SHEmptyRecycleBinW")
	procSetSuspendState  = powrprof.NewProc("SetSuspendState")
)

const (
	sherbnoconfirmation = 0x00000001
	sherbnoprogressui   = 0x00000002
	sherbnosound        = 0x00000004
)

func runSystemAction(id string) error {
	switch id {
	case "sys:lock":
		ret, _, err := procLockWorkStation.Call()
		if ret == 0 {
			return fmt.Errorf("锁屏失败: %v", err)
		}
		return nil
	case "sys:sleep":
		ret, _, err := procSetSuspendState.Call(0, 0, 0)
		if ret == 0 {
			return fmt.Errorf("进入睡眠失败: %v", err)
		}
		return nil
	case "sys:empty-recycle":
		ret, _, _ := procEmptyRecycleBinW.Call(0, 0, sherbnoconfirmation|sherbnoprogressui|sherbnosound)
		// S_OK (0) or E_UNEXPECTED (already empty: 0x8000FFFF)
		if ret != 0 && ret != 0x8000FFFF {
			return fmt.Errorf("清空回收站失败 (code=0x%x)", ret)
		}
		return nil
	case "sys:restart":
		res, _ := mygo.Dialog.Message(mygo.MessageOptions{
			Type:               mygo.MessageWarning,
			Message:            "确认重启电脑？",
			Detail:             "未保存的工作可能会丢失。",
			Buttons:            []string{"取消", "立即重启"},
			CancelButton:       0,
			DestructiveButtons: []int{1},
		})
		if res.Button != 1 {
			return nil
		}
		return startDetached("shutdown.exe", "/r", "/t", "0")
	case "sys:shutdown":
		res, _ := mygo.Dialog.Message(mygo.MessageOptions{
			Type:               mygo.MessageWarning,
			Message:            "确认关闭电脑？",
			Detail:             "未保存的工作可能会丢失。",
			Buttons:            []string{"取消", "立即关机"},
			CancelButton:       0,
			DestructiveButtons: []int{1},
		})
		if res.Button != 1 {
			return nil
		}
		return startDetached("shutdown.exe", "/s", "/t", "0")
	case "sys:taskmgr":
		return startDetached("taskmgr.exe")
	case "sys:regedit":
		return startDetached("regedit.exe")
	case "sys:settings":
		return mygo.Shell.OpenExternal("ms-settings:")
	case "sys:control":
		return startDetached("control.exe")
	case "sys:env":
		return startDetached("rundll32.exe", "sysdm.cpl,EditEnvironmentVariables")
	case "sys:terminal":
		if err := startDetached("wt.exe"); err == nil {
			return nil
		}
		return startDetached("powershell.exe")
	case "sys:cmd":
		return startDetached("cmd.exe")
	case "sys:services":
		return startDetached("mmc.exe", "services.msc")
	default:
		return fmt.Errorf("未知系统命令: %s", id)
	}
}

func startDetached(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: false}
	return cmd.Start()
}
