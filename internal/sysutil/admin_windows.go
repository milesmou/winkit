//go:build windows

package sysutil

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	shell32           = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteW = shell32.NewProc("ShellExecuteW")
)

// IsElevated reports whether the current process has Administrator privileges.
func IsElevated() bool {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return false
	}
	defer token.Close()

	var elevation uint32
	var returnedLen uint32
	err := windows.GetTokenInformation(
		token,
		windows.TokenElevation,
		(*byte)(unsafe.Pointer(&elevation)),
		uint32(unsafe.Sizeof(elevation)),
		&returnedLen,
	)
	if err != nil {
		return false
	}
	return elevation != 0
}

const restartFlag = "--winkit-restart-from="

const optimizationFlag = "--winkit-optimization"
const explorerFlag = "--winkit-explorer"

func ReopensOptimization(args []string) bool {
	return len(args) == 2 && strings.HasPrefix(args[0], restartFlag) && (args[1] == optimizationFlag || args[1] == explorerFlag)
}

func ReopensExplorer(args []string) bool {
	return ReopensOptimization(args) && args[1] == explorerFlag
}

// WaitForRelaunch runs before MyGo's single-instance check. While the old
// instance still answers, MyGo would forward this launch to it and exit.
func WaitForRelaunch(args []string) (bool, error) {
	if len(args) != 1 && !ReopensOptimization(args) {
		return false, nil
	}
	raw, ok := strings.CutPrefix(args[0], restartFlag)
	if !ok {
		return false, nil
	}
	pid, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || pid == 0 || pid == uint64(os.Getpid()) {
		return false, fmt.Errorf("invalid restart PID %q", raw)
	}
	process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err == windows.ERROR_INVALID_PARAMETER {
		return true, nil // The original process has already exited.
	}
	if err != nil {
		return true, fmt.Errorf("open previous WinKit process: %w", err)
	}
	defer windows.CloseHandle(process)
	result, err := windows.WaitForSingleObject(process, 15_000)
	if err != nil {
		return true, fmt.Errorf("wait for previous WinKit process: %w", err)
	}
	if result != windows.WAIT_OBJECT_0 {
		return true, fmt.Errorf("previous WinKit process did not exit (wait result %d)", result)
	}
	return true, nil
}

// RelaunchAsAdmin triggers a UAC elevation prompt to restart the current executable as Administrator.
func RelaunchAsAdmin(page string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cwd := filepath.Dir(exe)
	// This is an interactive restart, even if the old process started at login.
	args := restartFlag + strconv.Itoa(os.Getpid())
	if page == "explorer" {
		args += " " + explorerFlag
	} else if page == "optimization" {
		args += " " + optimizationFlag
	}

	verbPtr, err := syscall.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	exePtr, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	argsPtr, err := syscall.UTF16PtrFromString(args)
	if err != nil {
		return err
	}
	cwdPtr, err := syscall.UTF16PtrFromString(cwd)
	if err != nil {
		return err
	}

	ret, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(exePtr)),
		uintptr(unsafe.Pointer(argsPtr)),
		uintptr(unsafe.Pointer(cwdPtr)),
		windows.SW_SHOWNORMAL,
	)
	if ret <= 32 {
		if callErr == windows.ERROR_CANCELLED {
			return fmt.Errorf("已取消管理员授权，WinKit 将继续以当前权限运行")
		}
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("UAC 提权失败: %w", callErr)
		}
		return fmt.Errorf("UAC 提权被取消或失败 (code=%d)", ret)
	}
	return nil
}

// OpenRegeditAtKey sets Regedit's LastKey and launches regedit.exe directly at that key.
func OpenRegeditAtKey(fullKeyPath string) error {
	// Normalize short prefixes to full names expected by regedit.exe
	norm := fullKeyPath
	switch {
	case strings.HasPrefix(norm, `HKLM\`):
		norm = `HKEY_LOCAL_MACHINE\` + strings.TrimPrefix(norm, `HKLM\`)
	case strings.HasPrefix(norm, `HKCU\`):
		norm = `HKEY_CURRENT_USER\` + strings.TrimPrefix(norm, `HKCU\`)
	case strings.HasPrefix(norm, `HKCR\`):
		norm = `HKEY_CLASSES_ROOT\` + strings.TrimPrefix(norm, `HKCR\`)
	}
	if !strings.HasPrefix(norm, `Computer\`) && !strings.HasPrefix(norm, `计算机\`) {
		norm = `Computer\` + norm
	}

	// Write LastKey under HKCU\Software\Microsoft\Windows\CurrentVersion\Applets\Regedit
	if k, _, err := registry.CreateKey(
		registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Applets\Regedit`,
		registry.SET_VALUE,
	); err == nil {
		_ = k.SetStringValue("LastKey", norm)
		_ = k.Close()
	}

	verbPtr, _ := syscall.UTF16PtrFromString("open")
	exePtr, _ := syscall.UTF16PtrFromString("regedit.exe")
	ret, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(exePtr)),
		0,
		0,
		windows.SW_SHOWNORMAL,
	)
	if ret <= 32 {
		return fmt.Errorf("打开注册表编辑器失败: %v", callErr)
	}
	return nil
}
