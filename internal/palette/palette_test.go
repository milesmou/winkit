package palette

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo"
)

func testEngine(apps []mygo.InstalledApp) *Engine {
	e := NewEngine(Callbacks{})
	e.apps, e.appByID = indexApps(apps)
	return e
}

func TestSearchApps(t *testing.T) {
	e := testEngine([]mygo.InstalledApp{
		{Name: "Alpha", Path: "Zebra.exe"},
		{Name: "My Zebra", ID: "store"},
		{Name: "MyZebra", ID: "middle"},
		{Name: "Zebra", ID: "first"},
		{Name: "ZEBRA", ID: "second"},
		{Name: "Ze Blue Red", ID: "fuzzy"},
	})
	for query, want := range map[string][]string{
		" ZeBra ": {"first", "second", "store", "Zebra.exe", "middle"},
		"zbr":     {"store", "middle", "fuzzy", "first", "second", "Zebra.exe"},
		">zebra":  {},
	} {
		var got []string
		for _, item := range e.Search(query) {
			if item.Kind == KindApp {
				got = append(got, item.Payload)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("search %q got %v, want %v", query, got, want)
		}
	}
}

func TestSearchLimits(t *testing.T) {
	var apps []mygo.InstalledApp
	for i := 0; i < 50; i++ {
		name := fmt.Sprintf("Zebra %02d", i)
		apps = append(apps, mygo.InstalledApp{Name: name, ID: name})
	}
	e := testEngine(apps)
	if got := e.Search(""); len(got) != 11 || got[7].Title != "Zebra 07" || got[8].Kind != KindWinKit {
		t.Fatalf("unexpected default results: %v", got)
	}
	if got := e.Search("zebra"); len(got) != 24 || got[23].Title != "Zebra 23" {
		t.Fatalf("unexpected filtered results: %v", got)
	}
}

func TestSearchPromotesLaterMatches(t *testing.T) {
	var apps []mygo.InstalledApp
	for i := 0; i < 40; i++ {
		name := fmt.Sprintf("Editor %02d Terminal", i)
		apps = append(apps, mygo.InstalledApp{Name: name, ID: name})
	}
	apps = append(apps, mygo.InstalledApp{Name: "Terminal", ID: "terminal"})
	e := testEngine(apps)
	got := e.Search("terminal")
	if len(got) != 24 || got[0].ID != "app:terminal" || got[23].Title != "Editor 22 Terminal" {
		t.Fatalf("unexpected top matches: %v", got)
	}
	if got := e.Search("> terminal"); len(got) == 0 || got[0].ID != "sys:terminal" {
		t.Fatalf("unexpected command matches: %v", got)
	}
}

func TestSearchSpecialResults(t *testing.T) {
	e := testEngine(nil)
	for query, payload := range map[string]string{
		"128*45":                "5760",
		"卸载 记事本":                "tab:uninstaller:记事本",
		"https://example.com/A": "https://example.com/A",
	} {
		if got := e.Search(query); len(got) == 0 || got[0].Payload != payload {
			t.Errorf("search %q got %v, want first payload %q", query, got, payload)
		}
	}
}

func TestSearchPinyin(t *testing.T) {
	e := testEngine([]mygo.InstalledApp{
		{Name: "企业微信", ID: "work"},
		{Name: "微信", ID: "wechat"},
		{Name: "QQ音乐", ID: "qq"},
		{Name: "中国银行", ID: "bank"},
		{Name: "记事本", ID: "notes"},
		{Name: "重庆天气", ID: "weather"},
		{Name: "Windows 计算器", ID: "calc"},
	})
	for q, want := range map[string]string{
		"weixin": "app:wechat", " Wei Xin ": "app:wechat", "WX": "app:wechat",
		"weix": "app:wechat", "qywx": "app:work", "微信": "app:wechat",
		"qqyinyue": "app:qq", "qqyy": "app:qq", "yinyue": "app:qq",
		"zhongguoyinhang": "app:bank", "zgyh": "app:bank",
		"chongqing": "app:weather", "cqtq": "app:weather",
		"jsb": "app:notes", "jishiben": "app:notes",
		"jisuanqi": "app:calc", "windowsjsq": "app:calc",
		">rwglq": "sys:taskmgr", "> renwu guanliqi": "sys:taskmgr",
		"> cqdn": "sys:restart", "> jpg lq": "winkit:open-keymap",
		">弹窗拦截": "winkit:open-popups", ">xtgl": "winkit:open-management", ">开机启动项": "winkit:open-startup", ">解除占用": "winkit:open-locks",
		">yhsz": "winkit:open-optimization", ">sdxzq": "winkit:open-uninstaller", ">jpys": "winkit:toggle-keymap",
	} {
		got := e.Search(q)
		if len(got) == 0 || got[0].ID != want {
			t.Errorf("query %q: want %s first, got %v", q, want, got)
		}
	}
	for _, q := range []string{">wx", "eixin", "i s h i", "w+x"} {
		for _, item := range e.Search(q) {
			if item.Kind == KindApp {
				t.Errorf("query %q unexpectedly matched %v", q, item)
			}
		}
	}
}

func TestPinyinPreservesLiteralPriority(t *testing.T) {
	e := testEngine([]mygo.InstalledApp{
		{Name: "微信", ID: "wechat"},
		{Name: "WX Studio", ID: "literal"},
		{Name: "Windows X", ID: "fuzzy"},
	})
	got := e.Search("wx")
	if len(got) < 3 || got[0].ID != "app:literal" || got[1].ID != "app:wechat" {
		t.Fatalf("unexpected order: %v", got)
	}
}

func BenchmarkSearch(b *testing.B) {
	apps := make([]mygo.InstalledApp, 1000)
	for i := range apps {
		apps[i] = mygo.InstalledApp{
			Name: fmt.Sprintf("Editor %04d", i),
			Path: fmt.Sprintf("shell:AppsFolder\\Vendor.Editor%04d", i),
		}
	}
	e := testEngine(apps)
	for _, query := range []string{"", "ed", "etr", "missing"} {
		b.Run("q="+query, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				e.Search(query)
			}
		})
	}
}

func TestCaptureCommand(t *testing.T) {
	hidden, started := false, false
	e := NewEngine(Callbacks{HidePanel: func() { hidden = true }, Capture: func() { started = hidden }})
	for _, q := range []string{"截图", "长截图", ">jietu", "录屏", "翻译", "gif", "mp4"} {
		found := e.Search(q)
		if len(found) == 0 || found[0].Payload != "action:capture" {
			t.Fatalf("%s: %v", q, found)
		}
	}
	if _, err := e.Execute(e.Search("截图")[0]); err != nil || !started {
		t.Fatal("capture did not run after hide")
	}
}

func TestQuickSearch(t *testing.T) {
	e := testEngine([]mygo.InstalledApp{{Name: "Demo", Path: "app.exe"}, {Name: "Other", ID: "other"}})
	pin := []string{"other", "missing"}
	recent := []string{"other", "app.exe", "missing"}
	results := e.QuickSearch("", pin, recent)
	if len(results) != 2 || !results[0].Pinned || !results[1].Recent || results[1].Title != "Demo" {
		t.Fatal(results)
	}
	if results = e.QuickSearch("Other", pin, recent); len(results) == 0 || !results[0].Pinned {
		t.Fatal(results)
	}
	if _, ok := e.App("not in index"); ok {
		t.Fatal("unregistered application")
	}
}
