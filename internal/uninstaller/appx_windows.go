//go:build windows

package uninstaller

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// Use the system Windows PowerShell with the built-in Appx module. Hide the
// console at process creation: -WindowStyle Hidden can exit with 0xffffffff
// before a GUI-launched command writes any output.
func runAppxCommand(ctx context.Context, script string) ([]byte, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	exe := filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe")
	const prelude = `[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false); $ErrorActionPreference = 'Stop'; `
	cmd := exec.CommandContext(ctx, exe, "-NoProfile", "-NonInteractive", "-Command",
		prelude+"try { "+script+" } catch { [Console]::Error.WriteLine($_.Exception.Message); exit 1 }")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("Windows PowerShell：%s", msg)
		}
		return nil, fmt.Errorf("Windows PowerShell 未能完成操作（%w）", err)
	}
	return out, nil
}
