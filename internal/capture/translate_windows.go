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
	"unicode"

	"golang.org/x/sys/windows"
)

//go:embed ocr.ps1
var recognizeScript string

func Recognize(ctx context.Context, encoded, lang string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	if lang != "auto" && lang != "en" && lang != "zh" {
		return "", errors.New("未知识别语言")
	}
	script := "$ocrLanguage='" + lang + "'\n" + recognizeScript
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Stdin = strings.NewReader(encoded)
	out, err := cmd.Output()
	if err != nil {
		if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 3 {
			return "", errors.New("请在 Windows 语言选项中安装对应语言的光学字符识别功能")
		}
		return "", errors.New("Windows 文字识别失败，请缩小选区后重试")
	}
	text := strings.TrimSpace(string(out))
	if text == "" {
		return "", errors.New("未识别到文字，请重新框选")
	}
	return cleanOCR(text), nil
}

// Windows inserts separator spaces between recognized Han glyphs. Keep
// indentation, line breaks, and spaces in English and mixed-language text.
func cleanOCR(text string) string {
	chars := []rune(text)
	var out strings.Builder
	for i, ch := range chars {
		if ch == ' ' && i > 0 && i+1 < len(chars) && unicode.Is(unicode.Han, chars[i-1]) && unicode.Is(unicode.Han, chars[i+1]) {
			continue
		}
		out.WriteRune(ch)
	}
	return out.String()
}
