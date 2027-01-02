package community

import (
	"bytes"
	"testing"
	"winkit/internal/config"
)

func TestBundled(t *testing.T) {
	r := Load(t.TempDir()).Rules
	for _, tc := range []struct {
		exe, title, class string
		width             int
		corner, want      bool
	}{
		{"miniPage.exe", "", "Panel", 400, true, true},
		{"miniPage.exe", "", "Panel", 400, false, false},
		{"miniPage.exe", "今日热点", "Panel", 400, false, true},
		{"miniPage.exe", "今日热点", "Panel", 801, true, false},
		{"notminipage.exe", "热点", "Panel", 400, true, false},
		{"editor.exe", "弹窗 广告", "A78f38aH", 400, true, false},
		{"chrome.exe", "优惠券", "Panel", 400, true, false},
		{"Thunder.EXE", "Suspension-Renderer", "Chrome_WidgetWin_1", 750, false, true},
		{"Thunder.EXE", "Suspension-Renderer", "Other", 420, true, false},
		{"Thunder.EXE", "下载", "Chrome_WidgetWin_1", 420, true, false},
	} {
		w := config.PopupRule{Path: "C:/Program Files/App/" + tc.exe, Title: tc.title, Class: tc.class, Width: tc.width, Height: 280}
		if r.Match(w, tc.corner) != tc.want {
			t.Errorf("match %+v", tc)
		}
	}
}

func TestPriorityAndInvalidData(t *testing.T) {
	withException := bytes.ReplaceAll(bundled, []byte("steamwebhelper.exe"), []byte("minipage.exe"))
	rules, err := parse(withException)
	if err != nil {
		t.Fatal(err)
	}
	w := config.PopupRule{Path: "minipage.exe", Class: "SDL_App", Width: 340, Height: 200}
	if rules.Match(w, true) {
		t.Fatal("compound allow rule ignored")
	}
	w.Class = "Panel"
	if !rules.Match(w, true) {
		t.Fatal("partial allow rule matched")
	}
	for _, bad := range [][]byte{
		bytes.Replace(bundled, []byte(`"version": 1`), []byte(`"version": 2`), 1),
		bytes.Replace(bundled, []byte("contains"), []byte("regex"), 1),
		bytes.Replace(bundled, []byte("flashcenter.exe"), nil, 1),
		bytes.Replace(bundled, []byte("comment"), []byte("action"), 1),
		[]byte(`{"version":1,"rules":[]}`),
		append(bytes.Clone(bundled), 'x'),
	} {
		if _, err := parse(bad); err == nil {
			t.Error("accepted invalid rules")
		}
	}
}
