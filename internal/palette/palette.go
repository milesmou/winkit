package palette

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// ItemKind categorizes a Quick Launch search result.
type ItemKind string

const KindApp ItemKind = "app"

// ResultItem is one row displayed in Quick Launch.
type ResultItem struct {
	Pinned   bool     `json:"pinned,omitempty"`
	Recent   bool     `json:"recent,omitempty"`
	ID       string   `json:"id"`
	Kind     ItemKind `json:"kind"`
	Title    string   `json:"title"`
	Subtitle string   `json:"subtitle"`
	Badge    string   `json:"badge"`
	IconKey  string   `json:"iconKey,omitempty"` // app path for lazy icon lookup
	IconName string   `json:"iconName,omitempty"`
	Payload  string   `json:"payload"`
}

// Callbacks bridges palette actions to the rest of WinKit.
type Callbacks struct {
	Launch    func(mygo.InstalledApp) error
	Indexed   func()
	HidePanel func()
}

type indexedApp struct {
	item           ResultItem
	name, subtitle string // lowercased search keys
	pinyin         pinyinName
}

func indexApps(apps []mygo.InstalledApp, previous []indexedApp) ([]indexedApp, map[string]mygo.InstalledApp) {
	// Reuse immutable search keys and polyphonic readings across snapshots.
	byName := make(map[string]pinyinName, len(previous))
	for i := range previous {
		byName[previous[i].item.Title] = previous[i].pinyin
	}
	index := make([]indexedApp, 0, len(apps))
	byID := make(map[string]mygo.InstalledApp, len(apps))
	for _, app := range apps {
		key := cmp.Or(app.Path, app.ID)
		byID[key] = app
		sub := appSubtitle(app)
		py, ok := byName[app.Name]
		if !ok {
			py = indexPinyin(app.Name)
		}
		index = append(index, indexedApp{
			item: ResultItem{
				ID: "app:" + key, Kind: KindApp, Title: app.Name, Subtitle: sub,
				Badge: "应用", IconKey: app.Path, IconName: "app", Payload: key,
			},
			name: strings.ToLower(app.Name), subtitle: strings.ToLower(sub),
			pinyin: py,
		})
	}
	// MyGo normally returns this order already. Keep equal titles stable.
	slices.SortStableFunc(index, func(a, b indexedApp) int { return strings.Compare(a.name, b.name) })
	return index, byID
}

// Engine indexes installed apps and executes Quick Launch queries.
type Engine struct {
	mu        sync.RWMutex
	apps      []indexedApp
	appByID   map[string]mygo.InstalledApp
	icons     iconCache
	listApps  func() ([]mygo.InstalledApp, error)
	launch    func(mygo.InstalledApp) error
	failed    bool
	loading   bool
	closed    bool
	menus     menuWatch
	refreshed time.Time
	cb        Callbacks
}

// NewEngine creates a Quick Launch engine.
func NewEngine(cb Callbacks) *Engine {
	if cb.Launch == nil {
		cb.Launch = mygo.Shell.LaunchApp
	}
	return &Engine{
		appByID:  make(map[string]mygo.InstalledApp),
		listApps: mygo.Shell.InstalledApps,
		launch:   cb.Launch,
		cb:       cb,
	}
}

// RefreshApps reloads Windows Start Menu / UWP apps asynchronously.
func (e *Engine) RefreshApps() { e.refresh(false) }
func (e *Engine) EnsureApps()  { e.refresh(true) }
func (e *Engine) refresh(cached bool) {
	e.mu.Lock()
	if e.closed || e.loading || (cached && !e.failed && time.Since(e.refreshed) < 2*time.Minute && !e.menus.changed()) {
		e.mu.Unlock()
		return
	}
	previous := e.apps
	e.loading = true
	e.mu.Unlock()

	go func() {
		menus := watchMenus()
		apps, err := e.listApps()
		// Build the next snapshot without blocking searches or launches.
		index, byID := indexApps(apps, previous)
		e.mu.Lock()
		e.loading = false
		if e.closed {
			e.mu.Unlock()
			menus.close()
			return
		}
		old := e.menus
		e.menus = menus
		e.failed = err != nil
		if err == nil {
			e.apps, e.appByID = index, byID
			e.refreshed = time.Now()
		}
		e.mu.Unlock()
		old.close()
		if e.cb.Indexed != nil {
			e.cb.Indexed()
		}
	}()
}

func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	e.menus.close()
	e.menus = nil
}

// AppCount returns the number of indexed installed apps.
func (e *Engine) AppCount() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.apps)
}

type SearchResult struct {
	Items   []ResultItem `json:"items"`
	Loading bool         `json:"loading"`
	Failed  bool         `json:"failed"`
}

func (e *Engine) Results(q string, pinned, recent []string) SearchResult {
	e.mu.RLock()
	loading, failed := e.loading, e.failed
	e.mu.RUnlock()
	return SearchResult{Items: e.QuickSearch(q, pinned, recent), Loading: loading, Failed: failed}
}

func defaultApps(apps []indexedApp) []ResultItem {
	items := make([]ResultItem, min(len(apps), 8))
	for i := range items {
		items[i] = apps[i].item
	}
	return items
}

// Search returns ranked results for query.
func (e *Engine) Search(rawQuery string) []ResultItem {
	ql := strings.ToLower(strings.TrimSpace(rawQuery))
	e.mu.RLock()
	apps := e.apps
	e.mu.RUnlock()

	if ql == "" {
		return defaultApps(apps)
	}

	// Preserve the index order for equal scores and titles.
	const limit = 24
	type scored struct {
		item  ResultItem
		title string
		score int
	}
	var top [limit]scored
	n := 0
	add := func(item ResultItem, title string, score int) {
		i := n
		for i > 0 {
			prev := &top[i-1]
			if prev.score < score || (prev.score == score && prev.title <= title) {
				break
			}
			i--
		}
		if i == limit {
			return
		}
		n = min(n+1, limit)
		copy(top[i+1:n], top[i:n-1])
		top[i] = scored{item, title, score}
	}

	pyQuery := pinyinQuery(ql)
	for i := range apps {
		app := &apps[i]
		r := app.pinyin.score(pyQuery, matchScore(app.name, ql))
		if r < 0 {
			r = matchScore(app.subtitle, ql)
			if r < 0 {
				continue
			}
			r += 2
		}
		add(app.item, app.name, r)
		// Later apps cannot beat a full list of prefix matches.
		if n == limit && top[n-1].score == 0 {
			break
		}
	}
	out := make([]ResultItem, 0, n)
	for i := range n {
		out = append(out, top[i].item)
	}
	return out
}

// Execute only launches apps resolved against the current index.
func (e *Engine) Execute(item ResultItem) (string, error) {
	if item.Kind != KindApp {
		return "", fmt.Errorf("仅支持启动应用")
	}
	app, ok := e.App(item.Payload)
	if !ok {
		return "", fmt.Errorf("未找到应用，请刷新后再试")
	}
	if err := e.launch(app); err != nil {
		return "", fmt.Errorf("无法打开 %s，请刷新应用列表后重试：%w", app.Name, err)
	}
	if e.cb.HidePanel != nil {
		e.cb.HidePanel()
	}
	return "", nil
}

func appSubtitle(app mygo.InstalledApp) string {
	if app.Path != "" {
		base := filepath.Base(app.Path)
		dir := filepath.Base(filepath.Dir(app.Path))
		if dir != "" && dir != "." && dir != `\` {
			return dir + `\` + base
		}
		return base
	}
	if i := strings.LastIndex(app.ID, `\`); i >= 0 {
		return app.ID[i+1:]
	}
	return "Windows 应用"
}

// matchScore ranks hay against query q (0 = best, -1 = no match).
func matchScore(hay, q string) int {
	if q == "" {
		return 0
	}
	if strings.HasPrefix(hay, q) {
		return 0
	}
	if strings.Contains(hay, " "+q) || strings.Contains(hay, "-"+q) || strings.Contains(hay, "_"+q) {
		return 1
	}
	if strings.Contains(hay, q) {
		return 2
	}
	// Subsequence fuzzy match (e.g. "vsc" -> "visual studio code")
	rest := hay
	for _, r := range q {
		i := strings.IndexRune(rest, r)
		if i < 0 {
			return -1
		}
		rest = rest[i+len(string(r)):]
	}
	return 3
}

// Resolve saved IDs against the live index. Never launch a stored path directly.
func (e *Engine) App(id string) (mygo.InstalledApp, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	app, ok := e.appByID[id]
	return app, ok
}

func (e *Engine) QuickSearch(q string, pinned, recent []string) []ResultItem {
	if strings.TrimSpace(q) != "" {
		items := e.Search(q)
		for i := range items {
			items[i].Pinned = slices.Contains(pinned, items[i].Payload)
		}
		return items
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := []ResultItem{}
	seen := map[string]bool{}
	for i, ids := range [][]string{pinned, recent} {
		for _, id := range ids {
			a, ok := e.appByID[id]
			if !ok || seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, ResultItem{ID: "app:" + id, Kind: KindApp, Title: a.Name, Subtitle: appSubtitle(a), Badge: "应用", IconKey: a.Path, IconName: "app", Payload: id, Pinned: i == 0, Recent: i == 1})
		}
	}
	if len(out) == 0 {
		return defaultApps(e.apps)
	}
	return out
}
