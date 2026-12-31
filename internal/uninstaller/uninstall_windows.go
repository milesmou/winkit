//go:build windows

package uninstaller

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	shell32DLL         = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteEx = shell32DLL.NewProc("ShellExecuteExW")
	msiInstallFlagRe   = regexp.MustCompile(`(?i)(msiexec(?:\.exe)?\s+)/i(\s|\{)`)
)

const (
	seeMaskNoCloseProcess = 0x00000040
	errElevationRequired  = syscall.Errno(740)
)

type shellExecuteInfoW struct {
	cbSize         uint32
	fMask          uint32
	hwnd           uintptr
	lpVerb         *uint16
	lpFile         *uint16
	lpParameters   *uint16
	lpDirectory    *uint16
	nShow          int32
	hInstApp       uintptr
	lpIDList       uintptr
	lpClass        *uint16
	hkeyClass      uintptr
	dwHotKey       uint32
	hIconOrMonitor uintptr
	hProcess       windows.Handle
}

// RunUninstall executes the application's uninstaller and waits for it to finish.
func RunUninstall(app AppEntry, quiet bool) error {
	if app.Kind == KindUWP {
		if app.PackageFullName == "" {
			return errors.New("缺少 UWP PackageFullName")
		}
		script := fmt.Sprintf("$pkg = '%s'; Remove-AppxPackage -Package $pkg; if (Get-AppxPackage | Where-Object { $_.PackageFullName -eq $pkg }) { throw '应用仍处于安装状态' }", strings.ReplaceAll(app.PackageFullName, "'", "''"))
		if _, err := runAppxCommand(context.Background(), script); err != nil {
			return fmt.Errorf("卸载商店应用失败：%w", err)
		}
		return nil
	}

	rawCmd := strings.TrimSpace(app.UninstallString)
	if quiet && strings.TrimSpace(app.QuietUninstallString) != "" {
		rawCmd = strings.TrimSpace(app.QuietUninstallString)
	}
	if rawCmd == "" {
		return errors.New("该程序没有可用的卸载命令，请检查应用安装目录")
	}

	// Many MSI entries store "MsiExec.exe /I{GUID}" instead of "/X{GUID}".
	rawCmd = msiInstallFlagRe.ReplaceAllString(rawCmd, "${1}/X${2}")

	exePath, args := splitCommandLine(rawCmd)
	if exePath == "" {
		return fmt.Errorf("无法解析卸载命令: %s", rawCmd)
	}

	// First try direct CreateProcess with full raw command line.
	cmd := exec.Command(exePath)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: rawCmd,
	}
	err := cmd.Run()

	// If elevation is required (740) or executable needs shell verb, run via ShellExecuteExW("runas") and wait.
	if errors.Is(err, errElevationRequired) {
		err = shellExecuteAndWait("runas", exePath, args)
	}
	if err == nil {
		return confirmRemoval(app)
	}

	// Exit code 1602 = user cancelled MSI; treat gracefully.
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1602 {
		return errors.New("卸载已取消")
	}
	return fmt.Errorf("卸载程序退出异常: %w", err)
}

// Some uninstallers hand off to another process or return success on cancel.
func confirmRemoval(app AppEntry) error {
	root, sub, view, err := parseRegPath(app.RegistryPath, app.RegistryView)
	if err != nil || sub == "" {
		return errors.New("无法核实卸载条目，已跳过残留扫描")
	}
	k, err := registry.OpenKey(root, sub, registry.QUERY_VALUE|view)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("无法核实卸载状态，已跳过残留扫描：%w", err)
	}
	k.Close()
	return errors.New("卸载条目仍存在，可能已取消或尚未完成，已跳过残留扫描")
}

func shellExecuteAndWait(verb, file, params string) error {
	verbPtr, err := syscall.UTF16PtrFromString(verb)
	if err != nil {
		return err
	}
	filePtr, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	var paramsPtr *uint16
	if params != "" {
		paramsPtr, err = syscall.UTF16PtrFromString(params)
		if err != nil {
			return err
		}
	}

	sei := shellExecuteInfoW{
		cbSize:       uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		fMask:        seeMaskNoCloseProcess,
		lpVerb:       verbPtr,
		lpFile:       filePtr,
		lpParameters: paramsPtr,
		nShow:        windows.SW_SHOWNORMAL,
	}
	ret, _, callErr := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&sei)))
	if ret == 0 {
		return fmt.Errorf("启动提权卸载失败: %v", callErr)
	}
	if sei.hProcess == 0 {
		return errors.New("无法确认卸载程序是否已完成")
	}
	defer windows.CloseHandle(sei.hProcess)
	if result, err := windows.WaitForSingleObject(sei.hProcess, windows.INFINITE); err != nil || result != windows.WAIT_OBJECT_0 {
		return errors.New("等待卸载程序退出失败")
	}
	var code uint32
	if err := windows.GetExitCodeProcess(sei.hProcess, &code); err != nil {
		return err
	}
	if code == 1602 {
		return errors.New("卸载已取消")
	}
	if code != 0 {
		return fmt.Errorf("卸载程序返回代码 %d", code)
	}
	return nil
}

// splitCommandLine extracts the executable path and remaining argument string from a Windows command line.
func splitCommandLine(cmdLine string) (string, string) {
	s := strings.TrimSpace(cmdLine)
	if s == "" {
		return "", ""
	}
	if s[0] == '"' {
		if end := strings.Index(s[1:], `"`); end >= 0 {
			return s[1 : end+1], strings.TrimSpace(s[end+2:])
		}
		return strings.Trim(s, `"`), ""
	}
	// Handle unquoted paths with spaces like: C:\Program Files\App\unins000.exe /SILENT
	low := strings.ToLower(s)
	for _, ext := range []string{".exe", ".msi", ".bat", ".cmd"} {
		if idx := strings.Index(low, ext); idx >= 0 {
			end := idx + len(ext)
			if end == len(s) || s[end] == ' ' || s[end] == '\t' {
				return strings.TrimSpace(s[:end]), strings.TrimSpace(s[end:])
			}
		}
	}
	if sp := strings.IndexAny(s, " \t"); sp >= 0 {
		return s[:sp], strings.TrimSpace(s[sp+1:])
	}
	return s, ""
}
