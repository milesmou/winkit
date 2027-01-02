package management

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"winkit/internal/community"
	"winkit/internal/config"
)

var (
	popupUser        = windows.NewLazySystemDLL("user32.dll")
	popupMonitorAt   = popupUser.NewProc("MonitorFromWindow")
	popupMonitorInfo = popupUser.NewProc("GetMonitorInfoW")
	popupStyle       = popupUser.NewProc("GetWindowLongW")
	popupTitle       = popupUser.NewProc("GetWindowTextW")
	popupBounds      = popupUser.NewProc("GetWindowRect")
	popupOwner       = popupUser.NewProc("GetWindow")
	popupDPI         = popupUser.NewProc("GetDpiForWindow")
	popupEnabled     = popupUser.NewProc("IsWindowEnabled")
	watchShow        = popupUser.NewProc("SetWinEventHook")
	unwatchShow      = popupUser.NewProc("UnhookWinEvent")
)

func SamePopup(a, b config.PopupRule) bool {
	return a.Path != "" && a.Class != "" && strings.EqualFold(a.Path, b.Path) && a.Class == b.Class && a.Title == b.Title && a.Width == b.Width && a.Height == b.Height
}

func safePopup(style uint32, class, title string) bool {
	const (
		popup     = 0x80000000
		child     = 0x40000000
		minimized = 0x20000000
		maximized = 0x01000000
		disabled  = 0x08000000
		resize    = 0x40000
	)
	if style&popup == 0 || style&(child|minimized|maximized|disabled|resize) != 0 {
		return false
	}
	switch strings.ToLower(class) {
	case "", "#32770", "#32768", "tooltips_class32", "combolbox", "ime", "sysshadow", "msctfime ui", "progman", "workerw":
		return false
	}
	lower := strings.ToLower(title)
	for _, word := range []string{"安全", "防护", "病毒", "密码", "权限", "登录", "验证", "警告", "保存", "确认", "security", "antivirus", "password", "sign in", "permission", "warning", "confirm", "save as"} {
		if strings.Contains(lower, word) {
			return false
		}
	}
	return true
}

// Inspect only standalone popup windows of the current user. Exclude dialogs,
// disabled modal owners, elevated processes, system images and WinKit itself.
func inspectPopup(w windows.HWND) (config.PopupRule, uint32) {
	var empty config.PopupRule
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(w, &pid); err != nil || pid == 0 || pid == uint32(os.Getpid()) || !windows.IsWindowVisible(w) {
		return empty, 0
	}
	style, _, _ := popupStyle.Call(uintptr(w), ^uintptr(15)) // GWL_STYLE = -16
	if uint32(style)&0x80000000 == 0 {
		return empty, 0
	}
	if owner, _, _ := popupOwner.Call(uintptr(w), 4); owner != 0 {
		if enabled, _, _ := popupEnabled.Call(owner); enabled == 0 {
			return empty, 0
		}
	}
	var class [256]uint16
	if _, err := windows.GetClassName(w, &class[0], int32(len(class))); err != nil {
		return empty, 0
	}
	var text [512]uint16
	n, _, _ := popupTitle.Call(uintptr(w), uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)))
	if n >= uintptr(len(text)-1) {
		return empty, 0
	}
	rule := config.PopupRule{Class: windows.UTF16ToString(class[:]), Title: windows.UTF16ToString(text[:])}
	if !safePopup(uint32(style), rule.Class, rule.Title) {
		return empty, 0
	}
	var r windows.Rect
	if ok, _, _ := popupBounds.Call(uintptr(w), uintptr(unsafe.Pointer(&r))); ok == 0 {
		return empty, 0
	}
	dpi, _, _ := popupDPI.Call(uintptr(w))
	if dpi == 0 {
		return empty, 0
	}
	rule.Width = (int(r.Right-r.Left)*96 + int(dpi)/2) / int(dpi)
	rule.Height = (int(r.Bottom-r.Top)*96 + int(dpi)/2) / int(dpi)
	if rule.Width < 80 || rule.Height < 48 || rule.Width > 1024 || rule.Height > 820 {
		return empty, 0
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return empty, 0
	}
	defer windows.CloseHandle(h)
	if !sameUser(h) {
		return empty, 0
	}
	var token windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token) != nil {
		return empty, 0
	}
	defer token.Close()
	if token.IsElevated() {
		return empty, 0
	}
	var path [32768]uint16
	size := uint32(len(path))
	if windows.QueryFullProcessImageName(h, 0, &path[0], &size) != nil {
		return empty, 0
	}
	rule.Path = windows.UTF16ToString(path[:size])
	if systemImage(rule.Path) || strings.EqualFold(filepath.Base(rule.Path), "WinKit.exe") {
		return empty, 0
	}
	return rule, pid
}

func PopupCandidate(w windows.HWND) config.PopupRule {
	rule, _ := inspectPopup(w)
	return rule
}

// Compare with the work area on the popup's own monitor, in physical pixels.
func bottomCorner(w windows.HWND) bool {
	var info struct {
		Size          uint32
		Monitor, Work windows.Rect
		Flags         uint32
	}
	info.Size = uint32(unsafe.Sizeof(info))
	h, _, _ := popupMonitorAt.Call(uintptr(w), 0)
	if h == 0 {
		return false
	}
	if ok, _, _ := popupMonitorInfo.Call(h, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return false
	}
	var r windows.Rect
	if ok, _, _ := popupBounds.Call(uintptr(w), uintptr(unsafe.Pointer(&r))); ok == 0 {
		return false
	}
	dpi, _, _ := popupDPI.Call(uintptr(w))
	gap := int32(dpi) * 80 / 96
	near := func(d int32) bool { return -gap <= d && d <= gap }
	return near(info.Work.Bottom-r.Bottom) && (near(info.Work.Right-r.Right) || near(r.Left-info.Work.Left))
}

// A single out-of-context window-show subscription belongs to the UI thread.
// The callback only schedules work, and runs no code in the target process.
type popupMonitor struct {
	sync.Mutex
	hook      uintptr
	rules     []config.PopupRule
	allow     []string
	community *community.Rules
	pending   map[windows.HWND]time.Time
	batch     *time.Timer
}

var monitor popupMonitor

// WinEventProc passes DWORD/LONG values, even on x64. Reading a LONG as
// uintptr would sometimes reject CHILDID_SELF due to undefined upper bits.
var shownCallback = syscall.NewCallback(func(hook uintptr, event uint32, w windows.HWND, object, child int32, thread, at uint32) uintptr {
	if w != 0 && object == 0 && child == 0 {
		// Avoid queuing an inspection for each control in a newly shown window.
		if style, _, _ := popupStyle.Call(uintptr(w), ^uintptr(15)); uint32(style)&0x80000000 != 0 {
			monitor.schedule(w)
		}
	}
	return 0
})

// Allowlisted paths always win, followed by explicit rules and then the feed.
func (m *popupMonitor) matches(candidate config.PopupRule, w windows.HWND) bool {
	for _, path := range m.allow {
		if strings.EqualFold(path, candidate.Path) {
			return false
		}
	}
	for _, rule := range m.rules {
		if SamePopup(candidate, rule) {
			return rule.Enabled
		}
	}
	return m.community != nil && m.community.Match(candidate, bottomCorner(w))
}

func (m *popupMonitor) schedule(w windows.HWND) {
	m.Lock()
	defer m.Unlock()
	if (len(m.rules) == 0 && m.community == nil) || !m.pending[w].IsZero() || len(m.pending) >= 128 {
		return
	}
	m.pending[w] = time.Now().Add(160 * time.Millisecond)
	if m.batch == nil {
		m.armBatch(160 * time.Millisecond)
	}
}

// Group bursts into one wakeup, allowing each window to settle for at least
// 160 ms. The timer identity also invalidates inspections after a rule change.
func (m *popupMonitor) armBatch(delay time.Duration) {
	var timer *time.Timer
	timer = time.AfterFunc(delay+20*time.Millisecond, func() {
		m.Lock()
		if m.batch != timer {
			m.Unlock()
			return
		}
		now := time.Now()
		var ready []windows.HWND
		for w, when := range m.pending {
			if !when.After(now) {
				ready = append(ready, w)
			}
		}
		m.Unlock()
		for _, w := range ready {
			candidate, pid := inspectPopup(w)
			m.Lock()
			if m.batch != timer {
				m.Unlock()
				return
			}
			delete(m.pending, w)
			if pid != 0 && m.matches(candidate, w) {
				var current uint32
				if _, err := windows.GetWindowThreadProcessId(w, &current); err == nil && pid == current && windows.IsWindowVisible(w) {
					postMessage.Call(uintptr(w), 0x0010, 0, 0) // WM_CLOSE only
				}
			}
			m.Unlock()
		}
		m.Lock()
		defer m.Unlock()
		if m.batch != timer {
			return
		}
		m.batch = nil
		if len(m.pending) > 0 {
			next := 160 * time.Millisecond
			for _, when := range m.pending {
				next = min(next, time.Until(when))
			}
			m.armBatch(max(0, next))
		}
	})
	m.batch = timer
}

// ApplyPopups must run on the thread that owns the MyGo message loop.
func ApplyPopups(cfg config.Settings, feed *community.Rules) error {
	if !cfg.PopupEnabled || !cfg.PopupCommunity {
		feed = nil
	}
	var rules []config.PopupRule
	for _, rule := range cfg.PopupRules {
		if cfg.PopupEnabled && (rule.Enabled || feed != nil) && rule.Path != "" && rule.Class != "" {
			rules = append(rules, rule)
		}
	}
	if (len(rules) > 0 || feed != nil) && monitor.hook == 0 {
		const show = 0x8002                                              // EVENT_OBJECT_SHOW
		h, _, _ := watchShow.Call(show, show, 0, shownCallback, 0, 0, 2) // WINEVENT_SKIPOWNPROCESS
		if h == 0 {
			return errors.New("无法监听弹窗，请重新开启拦截")
		}
		monitor.hook = h
	}
	monitor.Lock()
	if monitor.batch != nil {
		monitor.batch.Stop()
		monitor.batch = nil
	}
	monitor.pending = make(map[windows.HWND]time.Time)
	monitor.allow = cfg.PopupAllow
	monitor.rules = rules
	monitor.community = feed
	monitor.Unlock()
	if len(rules) == 0 && feed == nil && monitor.hook != 0 {
		unwatchShow.Call(monitor.hook)
		monitor.hook = 0
	}
	return nil
}

func CheckPopup(w windows.HWND) { monitor.schedule(w) }
