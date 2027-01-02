package palette

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func testEngine(apps []mygo.InstalledApp) *Engine {
	e := NewEngine(Callbacks{})
	e.apps, e.appByID = indexApps(apps, nil)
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
	if got := e.Search(""); len(got) != 8 || got[7].Title != "Zebra 07" {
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
	if got := e.Search("> terminal"); len(got) != 0 {
		t.Fatalf("unexpected command matches: %v", got)
	}
}

func TestSearchOnlyReturnsApps(t *testing.T) {
	e := testEngine(nil)
	for _, q := range []string{"", "128*45", "=1+1", "卸载 微信", "uninstall test", "https://example.org", "C:/", "截图", "录屏", "任务管理器", ">rwglq", "键盘映射", "设置"} {
		if len(e.Search(q)) != 0 || len(e.QuickSearch(q, nil, nil)) != 0 {
			t.Errorf("unexpected non-app result for %q", q)
		}
	}
	e = testEngine([]mygo.InstalledApp{{Name: "Windows 计算器", ID: "calc"}})
	for _, q := range []string{"", "计算器", "jisuanqi"} {
		got := e.QuickSearch(q, []string{"missing"}, nil)
		if len(got) != 1 || got[0].Kind != KindApp || got[0].ID != "app:calc" {
			t.Errorf("query %q: %v", q, got)
		}
	}
}

func TestRejectNonAppAndMissingApp(t *testing.T) {
	e := NewEngine(Callbacks{HidePanel: func() { t.Error("invalid result hid panel") }})
	for _, kind := range []ItemKind{KindApp, "calc", "winkit", "url", "path", "system", ""} {
		if _, err := e.Execute(ResultItem{Kind: kind, Payload: "missing"}); err == nil {
			t.Errorf("accepted invalid %q result", kind)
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

func TestIndexRefreshAndLaunchFailure(t *testing.T) {
	changed := make(chan struct{}, 4)
	hidden := false
	e := NewEngine(Callbacks{Indexed: func() { changed <- struct{}{} }, HidePanel: func() { hidden = true }})
	defer e.Close()
	wait := func() {
		t.Helper()
		select {
		case <-changed:
		case <-time.After(5 * time.Second):
			t.Fatal("missing index notification")
		}
	}
	gate := make(chan struct{})
	e.listApps = func() ([]mygo.InstalledApp, error) {
		<-gate
		return []mygo.InstalledApp{{Name: "微信", Path: "demo.exe"}}, nil
	}
	e.EnsureApps()
	e.EnsureApps()
	if !e.Results("", nil, nil).Loading {
		t.Fatal("missing loading state")
	}
	close(gate)
	wait()
	e.listApps = func() ([]mygo.InstalledApp, error) { return nil, errors.New("offline") }
	e.RefreshApps()
	wait()
	result := e.Results("wx", nil, nil)
	if !result.Failed || result.Loading || len(result.Items) != 1 {
		t.Fatal(result)
	}
	e.launch = func(mygo.InstalledApp) error { return errors.New("uninstalled") }
	if _, err := e.Execute(result.Items[0]); err == nil || hidden {
		t.Fatal(err, hidden)
	}
	e.launch = func(a mygo.InstalledApp) error {
		if a.Path != "demo.exe" {
			t.Fatal(a)
		}
		return nil
	}
	if _, err := e.Execute(result.Items[0]); err != nil || !hidden {
		t.Fatal(err, hidden)
	}
	e.listApps = func() ([]mygo.InstalledApp, error) { return nil, nil }
	e.EnsureApps()
	wait()
	if r := e.Results("", nil, nil); r.Failed || r.Loading || len(r.Items) > 0 {
		t.Fatal(r)
	}
}
func TestIconLRU(t *testing.T) {
	var c iconCache
	calls := 0
	for _, key := range []string{"a", "b", "a", "c", "a", "b"} {
		if v := c.get(key, 2, func() string { calls++; return key }); v != key {
			t.Fatal(v)
		}
	}
	if calls != 4 || c.recent.Len() != 2 {
		t.Fatal(calls)
	}
	if c.get("x", 2, func() string { return "" }) != "" || c.get("x", 2, func() string { return "ok" }) != "ok" {
		t.Fatal("cached failure")
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if c.get("single", 2, func() string { calls++; time.Sleep(time.Millisecond); return "icon" }) != "icon" {
				t.Error("bad icon")
			}
		})
	}
	wg.Wait()
	if calls != 5 {
		t.Fatal(calls)
	}
}
