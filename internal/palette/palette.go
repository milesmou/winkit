package palette

import (
	"cmp"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// ItemKind categorizes a Command Palette search result.
type ItemKind string

const (
	KindApp      ItemKind = "app"
	KindCalc     ItemKind = "calc"
	KindSystem   ItemKind = "system"
	KindWinKit   ItemKind = "winkit"
	KindOpenPath ItemKind = "path"
	KindOpenURL  ItemKind = "url"
)

// ResultItem is one row displayed in the Command Palette.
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
	Indexed          func()
	HidePanel        func()
	Capture          func()
	OpenMainTab      func(tab string, search string)
	ToggleKeymap     func() (bool, error)
	IsKeymapEnabled  func() bool
	ShowNotification func(title, body string)
}

type sysCmdDef struct {
	id       string
	title    string
	subtitle string
	keywords string
	iconName string
}

var builtinSysCmds = []sysCmdDef{
	{id: "sys:lock", title: "锁定屏幕", subtitle: "Lock Workstation", keywords: "lock suoping 锁屏 锁定", iconName: "lock"},
	{id: "sys:sleep", title: "睡眠", subtitle: "将电脑置于睡眠状态", keywords: "sleep shuimian 睡眠 休眠", iconName: "moon"},
	{id: "sys:empty-recycle", title: "清空回收站", subtitle: "Empty Recycle Bin", keywords: "recycle trash qingkong 回收站 清空 垃圾桶", iconName: "trash"},
	{id: "sys:taskmgr", title: "任务管理器", subtitle: "Task Manager (taskmgr.exe)", keywords: "taskmgr process cpu 任务管理器 进程", iconName: "activity"},
	{id: "sys:settings", title: "Windows 设置", subtitle: "打开系统设置 (ms-settings:)", keywords: "settings shezhi 设置 系统设置", iconName: "settings"},
	{id: "sys:terminal", title: "终端 / PowerShell", subtitle: "打开 Windows Terminal 或 PowerShell", keywords: "terminal wt powershell shell 终端 命令行", iconName: "terminal"},
	{id: "sys:cmd", title: "命令提示符 (CMD)", subtitle: "打开 cmd.exe", keywords: "cmd command 命令提示符", iconName: "terminal"},
	{id: "sys:regedit", title: "注册表编辑器", subtitle: "Registry Editor (regedit.exe)", keywords: "regedit registry zhucebiao 注册表", iconName: "database"},
	{id: "sys:env", title: "环境变量设置", subtitle: "编辑系统与用户环境变量", keywords: "env path environment huanjingbianliang 环境变量", iconName: "sliders"},
	{id: "sys:control", title: "控制面板", subtitle: "Control Panel (control.exe)", keywords: "control panel kongzhimianban 控制面板", iconName: "sliders"},
	{id: "sys:services", title: "系统服务 (services.msc)", subtitle: "管理 Windows 后台服务", keywords: "services fuwu 服务", iconName: "sliders"},
	{id: "sys:restart", title: "重启电脑", subtitle: "Restart Windows（将弹出确认）", keywords: "restart reboot chongqi 重启", iconName: "refresh"},
	{id: "sys:shutdown", title: "关闭电脑", subtitle: "Shut Down Windows（将弹出确认）", keywords: "shutdown poweroff guanji 关机", iconName: "power"},
}

type indexedApp struct {
	item           ResultItem
	name, subtitle string // lowercased search keys
	pinyin         pinyinName
}

func indexApps(apps []mygo.InstalledApp) ([]indexedApp, map[string]mygo.InstalledApp) {
	index := make([]indexedApp, 0, len(apps))
	byID := make(map[string]mygo.InstalledApp, len(apps))
	for _, app := range apps {
		key := cmp.Or(app.Path, app.ID)
		byID[key] = app
		sub := appSubtitle(app)
		index = append(index, indexedApp{
			item: ResultItem{
				ID: "app:" + key, Kind: KindApp, Title: app.Name, Subtitle: sub,
				Badge: "应用", IconKey: app.Path, IconName: "app", Payload: key,
			},
			name: strings.ToLower(app.Name), subtitle: strings.ToLower(sub),
			pinyin: indexPinyin(app.Name),
		})
	}
	// MyGo normally returns this order already. Keep equal titles stable.
	slices.SortStableFunc(index, func(a, b indexedApp) int { return strings.Compare(a.name, b.name) })
	return index, byID
}

// Engine indexes installed apps and executes Command Palette queries.
type Engine struct {
	mu        sync.RWMutex
	apps      []indexedApp
	appByID   map[string]mygo.InstalledApp
	iconCache map[string]string // path -> data:image/png;base64,...
	loading   bool
	refreshed time.Time
	cb        Callbacks
}

// NewEngine creates a Command Palette engine.
func NewEngine(cb Callbacks) *Engine {
	return &Engine{
		appByID:   make(map[string]mygo.InstalledApp),
		iconCache: make(map[string]string),
		cb:        cb,
	}
}

// RefreshApps reloads Windows Start Menu / UWP apps asynchronously.
func (e *Engine) RefreshApps() { e.refresh(false) }
func (e *Engine) EnsureApps()  { e.refresh(true) }
func (e *Engine) refresh(cached bool) {
	e.mu.Lock()
	if e.loading || (cached && time.Since(e.refreshed) < 2*time.Minute) {
		e.mu.Unlock()
		return
	}
	e.loading = true
	e.mu.Unlock()

	go func() {
		apps, err := mygo.Shell.InstalledApps()
		// Build the next snapshot without blocking searches or launches.
		index, byID := indexApps(apps)
		e.mu.Lock()
		e.loading = false
		if err == nil {
			e.apps, e.appByID = index, byID
			e.refreshed = time.Now()
		}
		e.mu.Unlock()
		if err == nil && e.cb.Indexed != nil {
			e.cb.Indexed()
		}
	}()
}

// AppCount returns the number of indexed installed apps.
func (e *Engine) AppCount() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.apps)
}

// GetIcon returns a cached base64 PNG data URI for an app path.
func (e *Engine) GetIcon(path string) string {
	if path == "" {
		return ""
	}
	e.mu.RLock()
	if cached, ok := e.iconCache[path]; ok {
		e.mu.RUnlock()
		return cached
	}
	e.mu.RUnlock()

	data, err := mygo.Shell.FileIcon(path, 48)
	uri := ""
	if err == nil && len(data) > 0 {
		uri = "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
	}

	e.mu.Lock()
	if len(e.iconCache) > 512 {
		// Prevent unbounded growth
		e.iconCache = make(map[string]string)
	}
	e.iconCache[path] = uri
	e.mu.Unlock()
	return uri
}

type indexedCommand struct {
	item   ResultItem
	text   string
	pinyin pinyinName
	offset int
}

var (
	commandsOff = indexCommands(false)
	commandsOn  = indexCommands(true)
)

func indexCommands(kmOn bool) []indexedCommand {
	kmLabel := "开启键盘映射"
	if kmOn {
		kmLabel = "暂停键盘映射"
	}
	commands := []indexedCommand{
		{
			item: ResultItem{
				ID:       "winkit:toggle-keymap",
				Kind:     KindWinKit,
				Title:    kmLabel,
				Subtitle: "一键切换 WinKit 全局键盘映射引擎状态",
				Badge:    "键盘管理",
				IconName: "keyboard",
				Payload:  "action:toggle-keymap",
			},
			text: "keymap keyboard toggle 键盘 映射 开关 快捷键",
		},
		{
			item: ResultItem{
				ID:       "winkit:open-keymap",
				Kind:     KindWinKit,
				Title:    "打开键盘管理器",
				Subtitle: "管理单键重映射、组合键映射与应用作用域规则",
				Badge:    "WinKit",
				IconName: "keyboard",
				Payload:  "tab:keymap:",
			},
			text: "keymap keyboard remap 键盘管理器 改键",
		},
		{
			item: ResultItem{
				ID:       "winkit:open-uninstaller",
				Kind:     KindWinKit,
				Title:    "打开深度卸载器",
				Subtitle: "管理已安装应用，卸载后检查文件和注册表残留",
				Badge:    "WinKit",
				IconName: "trash",
				Payload:  "tab:uninstaller:",
			},
			text: "uninstall geek remove clean 卸载 深度卸载 清理",
		},
		{
			item: ResultItem{
				ID: "winkit:capture", Kind: KindWinKit, Title: "截图与录屏", Subtitle: "贴图、提取文字、长截图、翻译或录屏",
				Badge: "WinKit", IconName: "capture", Payload: "action:capture",
			}, text: "截图 录屏 截屏 贴图 提取文字 长截图 翻译 文字识别 截图翻译 录制 视频录制 capture screenshot snip screen record gif mp4 ocr translate changjietu fanyi",
		},
		{item: ResultItem{
			ID: "winkit:open-management", Kind: KindWinKit, Title: "打开系统管理",
			Subtitle: "按位置管理右键菜单选项", Badge: "WinKit", IconName: "settings", Payload: "tab:management:menu",
		}, text: "右键菜单 菜单管理 context menu management yjcd"},
		{item: ResultItem{
			ID: "winkit:open-startup", Kind: KindWinKit, Title: "开机启动项",
			Subtitle: "管理登录时自动运行的程序", Badge: "WinKit", IconName: "power", Payload: "tab:management:startup",
		}, text: "开机自启 启动项管理 startup"},
		{item: ResultItem{
			ID: "winkit:open-popups", Kind: KindWinKit, Title: "弹窗拦截", Subtitle: "选取广告弹窗或管理拦截规则", Badge: "WinKit", IconName: "shield", Payload: "tab:management:popups",
		}, text: "广告拦截 popup blocker tclj"},
		{item: ResultItem{
			ID: "winkit:open-locks", Kind: KindWinKit, Title: "文件占用",
			Subtitle: "查找正在使用文件的程序并请求关闭", Badge: "WinKit", IconName: "lock", Payload: "tab:management:locks",
		}, text: "解除占用 文件解锁 unlock"},
		{item: ResultItem{
			ID:       "winkit:open-optimization",
			Kind:     KindWinKit,
			Title:    "打开优化设置",
			Subtitle: "管理 Windows 搜索、小组件、自动更新和安全设置",
			Badge:    "WinKit",
			IconName: "sliders",
			Payload:  "tab:optimization:",
		},
			text: "optimization tweaks uac ceip 搜索热点 小组件 微软客户体验改善计划 windows更新 自动更新 智能应用控制 用户账户控制",
		},
		{
			item: ResultItem{
				ID: "winkit:settings", Kind: KindWinKit, Title: "WinKit 设置", Subtitle: "外观、快捷键、配置与更新", Badge: "WinKit", IconName: "settings", Payload: "tab:settings:"},
			text: "settings 快捷键 截图快捷键 主题 自启动 配置备份 应用更新",
		},
		{item: ResultItem{
			ID:       "winkit:open-overview",
			Kind:     KindWinKit,
			Title:    "打开 WinKit 控制台",
			Subtitle: "查看常用工具与运行状态",
			Badge:    "WinKit",
			IconName: "home",
			Payload:  "tab:overview:",
		},
			text: "winkit home settings dashboard 主页 设置 控制台",
		},
	}

	for i := range commands {
		cmd := &commands[i]
		cmd.text = strings.ToLower(cmd.item.Title) + " " + cmd.text
		cmd.pinyin = indexPinyin(cmd.item.Title)
		cmd.offset = 1
	}
	for _, sc := range builtinSysCmds {
		commands = append(commands, indexedCommand{
			item: ResultItem{
				ID: sc.id, Kind: KindSystem, Title: sc.title, Subtitle: sc.subtitle,
				Badge: "系统命令", IconName: sc.iconName, Payload: sc.id,
			},
			text:   strings.ToLower(sc.title + " " + sc.subtitle + " " + sc.keywords),
			pinyin: indexPinyin(sc.title), offset: 2,
		})
	}
	return commands
}

// Search returns ranked results for query.
func (e *Engine) Search(rawQuery string) []ResultItem {
	q := strings.TrimSpace(rawQuery)
	ql := strings.ToLower(q)

	var out []ResultItem

	// 1. Live Calculator (highest priority when query is a math expression)
	if res, ok := EvalMath(q); ok {
		out = append(out, ResultItem{
			ID:       "calc:result",
			Kind:     KindCalc,
			Title:    res,
			Subtitle: fmt.Sprintf("计算结果 · %s（按 Enter 复制）", q),
			Badge:    "计算器",
			IconName: "calculator",
			Payload:  res,
		})
	}

	// 2. Direct URL or Local Path detection
	if strings.HasPrefix(ql, "http://") || strings.HasPrefix(ql, "https://") {
		out = append(out, ResultItem{
			ID:       "url:open",
			Kind:     KindOpenURL,
			Title:    "在浏览器打开 " + q,
			Subtitle: "使用系统默认浏览器访问该网址",
			Badge:    "网址",
			IconName: "globe",
			Payload:  q,
		})
	} else if len(q) >= 3 && q[1] == ':' && (q[2] == '\\' || q[2] == '/') {
		if _, err := os.Stat(q); err == nil {
			out = append(out, ResultItem{
				ID:       "path:open",
				Kind:     KindOpenPath,
				Title:    "打开路径 " + filepath.Base(q),
				Subtitle: q,
				Badge:    "路径",
				IconName: "folder",
				Payload:  q,
			})
		}
	}

	// 3. Dedicated prefix: `uninstall <app>` / `卸载 <app>`
	for _, pfx := range []string{"uninstall ", "u ", "卸载 "} {
		if strings.HasPrefix(ql, pfx) {
			term := strings.TrimSpace(q[len(pfx):])
			out = append(out, ResultItem{
				ID:       "winkit:uninstall-search",
				Kind:     KindWinKit,
				Title:    fmt.Sprintf("在深度卸载器中搜索 “%s”", term),
				Subtitle: "打开 WinKit 深度卸载器并定位该程序",
				Badge:    "深度卸载",
				IconName: "trash",
				Payload:  "tab:uninstaller:" + term,
			})
			break
		}
	}

	// 4. Dedicated prefix `>` for system & WinKit commands only
	onlyCommands := strings.HasPrefix(q, ">")
	cmdQuery := ql
	if onlyCommands {
		cmdQuery = strings.TrimSpace(strings.TrimPrefix(ql, ">"))
	}

	commands := commandsOff
	if e.cb.IsKeymapEnabled != nil && e.cb.IsKeymapEnabled() {
		commands = commandsOn
	}

	e.mu.RLock()
	apps := e.apps
	e.mu.RUnlock()

	if q == "" {
		out = make([]ResultItem, 0, 11)
		for _, app := range apps[:min(len(apps), 8)] {
			out = append(out, app.item)
		}
		for _, wc := range commands[:3] {
			out = append(out, wc.item)
		}
		return out
	}

	// Keep only the best 24 matches. Insert after equal scores and titles
	// to preserve the previous stable ordering across commands and apps.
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

	pyQuery := pinyinQuery(cmdQuery)
	for _, cmd := range commands {
		if r := cmd.pinyin.score(pyQuery, matchScore(cmd.text, cmdQuery)); r >= 0 {
			add(cmd.item, strings.ToLower(cmd.item.Title), r+cmd.offset)
		}
	}

	if !onlyCommands {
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
	}

	out = slices.Grow(out, n)
	for i := range n {
		out = append(out, top[i].item)
	}
	return out
}

// Execute runs the selected Command Palette item.
func (e *Engine) Execute(item ResultItem) (string, error) {
	if e.cb.HidePanel != nil {
		e.cb.HidePanel()
	}

	switch item.Kind {
	case KindCalc:
		mygo.Clipboard.WriteText(item.Payload)
		return "已复制结果: " + item.Payload, nil
	case KindOpenURL:
		return "", mygo.Shell.OpenExternal(item.Payload)
	case KindOpenPath:
		return "", mygo.Shell.OpenPath(item.Payload)
	case KindApp:
		e.mu.RLock()
		app, ok := e.appByID[item.Payload]
		e.mu.RUnlock()
		if !ok {
			return "", fmt.Errorf("未找到应用: %s", item.Title)
		}
		return "", mygo.Shell.LaunchApp(app)
	case KindSystem:
		return "", runSystemAction(item.Payload)
	case KindWinKit:
		if item.Payload == "action:capture" && e.cb.Capture != nil {
			e.cb.Capture()
			return "", nil
		}
		if item.Payload == "action:toggle-keymap" {
			if e.cb.ToggleKeymap != nil {
				enabled, err := e.cb.ToggleKeymap()
				if err != nil {
					return "", err
				}
				if enabled {
					return "键盘映射已开启", nil
				}
				return "键盘映射已暂停", nil
			}
			return "", nil
		}
		if strings.HasPrefix(item.Payload, "tab:") {
			rest := strings.TrimPrefix(item.Payload, "tab:")
			tab, search, _ := strings.Cut(rest, ":")
			if e.cb.OpenMainTab != nil {
				e.cb.OpenMainTab(tab, search)
			}
			return "", nil
		}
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
			if items[i].Kind == KindApp {
				items[i].Pinned = slices.Contains(pinned, items[i].Payload)
			}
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
		for _, cmd := range commandsOff[1:6] {
			out = append(out, cmd.item)
		}
	}
	return out
}
