package capture

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"net/url"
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

// Translate sends only the text the user has reviewed. MyMemory accepts up
// to 500 UTF-8 bytes per segment. Don't log URLs or propagate request errors.
func Translate(ctx context.Context, text string) (string, error) {
	text = strings.TrimSpace(text)
	if len(text) == 0 || len(text) > 4000 {
		return "", errors.New("请将原文控制在 1 到 4000 字节之间")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var parts []string
	for len(text) > 0 {
		n := len(text)
		if n > 500 {
			n = strings.LastIndexAny(text[:500], " \n\t")
			if n <= 0 {
				return "", errors.New("单个词过长，请分段翻译")
			}
		}
		q := url.Values{"q": {text[:n]}, "langpair": {"en|zh-CN"}}
		req, err := http.NewRequestWithContext(ctx, "GET", "https://api.mymemory.translated.net/get?"+q.Encode(), nil)
		if err != nil {
			return "", errors.New("无法创建翻译请求")
		}
		resp, err := client.Do(req)
		if err != nil {
			return "", errors.New("连接翻译服务失败，请检查网络")
		}
		var result struct {
			ResponseStatus int
			ResponseData   struct{ TranslatedText string }
		}
		err = json.NewDecoder(resp.Body).Decode(&result)
		resp.Body.Close()
		if resp.StatusCode == 429 || result.ResponseStatus == 429 {
			return "", errors.New("今日翻译额度已用完")
		}
		if err != nil || resp.StatusCode != 200 || result.ResponseStatus != 200 || result.ResponseData.TranslatedText == "" {
			return "", errors.New("翻译服务暂不可用，请稍后重试")
		}
		parts = append(parts, html.UnescapeString(result.ResponseData.TranslatedText))
		text = strings.TrimSpace(text[n:])
	}
	return strings.Join(parts, ""), nil
}
