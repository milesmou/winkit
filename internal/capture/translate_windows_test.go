package capture

import "testing"

func TestCleanOCR(t *testing.T) {
	if got := cleanOCR("文 字 提 取 WinKit OCR\r\n第 二 行"); got != "文字提取 WinKit OCR\r\n第二行" {
		t.Fatal(got)
	}
}
