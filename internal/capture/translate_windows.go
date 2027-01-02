package capture

import (
	"context"
	_ "embed"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

//go:embed ocr.ps1
var recognizeScript string

func Recognize(ctx context.Context, encoded string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", recognizeScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Stdin = strings.NewReader(encoded)
	out, err := cmd.Output()
	if err != nil {
		if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 3 {
			return "", errors.New("请在 Windows 语言选项中安装英语光学字符识别功能")
		}
		return "", errors.New("Windows 文字识别失败，请缩小选区后重试")
	}
	text := strings.TrimSpace(string(out))
	if text == "" {
		return "", errors.New("未识别到英文，请重新框选")
	}
	return text, nil
}
