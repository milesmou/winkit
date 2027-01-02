package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"golang.org/x/sys/windows"

	"winkit/internal/config"
	"winkit/internal/keymap"
	"winkit/internal/management"
	"winkit/internal/optimization"
	"winkit/internal/palette"
	"winkit/internal/sysutil"
	"winkit/internal/uninstaller"
)

// NavPayload instructs the main window to switch to a specific tab and optional search filter.
type NavPayload struct {
	Tab    string `json:"tab"`
	Search string `json:"search,omitempty"`
}

// OverviewState summarizes the overall WinKit runtime & configuration state.
type OverviewState struct {
	Version               string            `json:"version"`
	Updates               UpdatePreferences `json:"updates"`
	GoVersion             string            `json:"goVersion"`
	IsAdmin               bool              `json:"isAdmin"`
	OpenAtLogin           bool              `json:"openAtLogin"`
	SilentAtLogin         bool              `json:"silentAtLogin"`
	CaptureShortcut       string            `json:"captureShortcut"`
	CaptureShortcutActive bool              `json:"captureShortcutActive"`
	PaletteShortcut       string            `json:"paletteShortcut"`
	ActiveShortcut        string            `json:"activeShortcut"`
	ShortcutActive        bool              `json:"shortcutActive"`
	ShortcutError         string            `json:"shortcutError,omitempty"`
	Theme                 string            `json:"theme"`
	IndexedApps           int               `json:"indexedApps"`
	KeymapStatus          keymap.Status     `json:"keymapStatus"`
	ConfigNotice          string            `json:"configNotice,omitempty"`
	DataDir               string            `json:"dataDir"`
	ShowSystemApps        bool              `json:"showSystemApps"`
	TrashLeftovers        bool              `json:"trashLeftovers"`
}

// KeymapState bundles engine status and all configured remap rules.
type KeymapState struct {
	Status         keymap.Status          `json:"status"`
	KeyRemaps      []config.KeyRemap      `json:"keyRemaps"`
	ShortcutRemaps []config.ShortcutRemap `json:"shortcutRemaps"`
}

// Events emitted from Go to frontend pages.
var (
	PaletteIndexed = mygo.NewEvent[int]("palette:indexed")
	PaletteOpened  = mygo.NewEvent[bool]("palette:opened")
	NavigateTab    = mygo.NewEvent[NavPayload]("nav:tab")
	KeymapChanged  = mygo.NewEvent[keymap.Status]("keymap:changed")
	PopupsChanged  = mygo.NewEvent[PopupState]("popups:changed")
	LoginChanged   = mygo.NewEvent[bool]("login:changed")
	UpdatesChanged = mygo.NewEvent[UpdatePreferences]("updates:changed")
)

type winKitApp struct {
	mu                sync.RWMutex
	store             *config.Store
	paletteEngine     *palette.Engine
	keymapEngine      *keymap.Engine
	startUpdates      func()
	mainWin           *mygo.Window
	mainLoaded        bool
	mainIdle          *time.Timer
	resumeTab         string
	pendingNavigation *NavPayload
	panelWin          *mygo.Window
	tray              *mygo.Tray
	trayMenu          *mygo.Menu
	activeShortcut    string
	activeCapture     string
	shortcutMu        sync.Mutex
	quitting          bool
	restarting        atomic.Bool
	scanMu            sync.Mutex
	pendingScan       uninstaller.ScanResult
	panelIdle         *time.Timer
}

var app = &winKitApp{
	keymapEngine: keymap.NewEngine(),
}

// ---- Bound Services ----

// AppService exposes general WinKit controls, settings, and window navigation.
type AppService struct{}

// GetOverview returns live status and configuration for the Overview dashboard.
func (AppService) GetOverview() OverviewState {
	cfg := app.store.Get()
	app.mu.RLock()
	activeSC := app.activeShortcut
	captureActive := app.activeCapture == cfg.CaptureShortcut && app.activeCapture != ""
	app.mu.RUnlock()
	var scErr string
	if activeSC == "" {
		scErr = "未能注册全局快捷键，请在下方更换组合键。"
	} else if activeSC != cfg.PaletteShortcut {
		scErr = fmt.Sprintf("%s 暂不可用，本次使用 %s。下次启动将重试 %s。", cfg.PaletteShortcut, activeSC, cfg.PaletteShortcut)
	}

	return OverviewState{
		Version:               mygo.App.Version(),
		Updates:               updatePreferences(),
		GoVersion:             runtime.Version(),
		IsAdmin:               sysutil.IsElevated(),
		OpenAtLogin:           mygo.App.OpenAtLogin(),
		SilentAtLogin:         cfg.SilentAtLogin,
		PaletteShortcut:       cfg.PaletteShortcut,
		CaptureShortcut:       cfg.CaptureShortcut,
		CaptureShortcutActive: captureActive,
		ActiveShortcut:        activeSC,
		ShortcutActive:        activeSC != "",
		ShortcutError:         scErr,
		Theme:                 cfg.Theme,
		IndexedApps:           app.paletteEngine.AppCount(),
		KeymapStatus:          app.keymapEngine.Status(),
		DataDir:               app.store.Dir(),
		ConfigNotice:          app.store.Notice(),
		ShowSystemApps:        cfg.ShowSystemApps,
		TrashLeftovers:        cfg.TrashLeftovers,
	}
}

// UpdatePaletteShortcut changes the global hotkey that opens Quick Launch.
func (AppService) UpdatePaletteShortcut(shortcut string) (OverviewState, error) {
	sc := strings.TrimSpace(shortcut)
	err := app.bindShortcut(sc, false, true, mygo.GlobalShortcut)
	mygo.RunOnMain(app.syncTrayMenu)
	return AppService{}.GetOverview(), err
}

// UpdateCaptureShortcut retries the requested shortcut without replacing it
// with an unrelated combination when another application owns it.
func (AppService) UpdateCaptureShortcut(shortcut string) (OverviewState, error) {
	if err := app.bindCaptureShortcut(strings.TrimSpace(shortcut), mygo.GlobalShortcut); err != nil {
		return AppService{}.GetOverview(), err
	}
	mygo.RunOnMain(app.syncTrayMenu)
	return AppService{}.GetOverview(), nil
}

type shortcutRegistry interface {
	Register(string, func()) error
	Unregister(string)
}

func checkShortcut(sc, other string) error {
	mods, vk, err := keymap.ParseCombo(sc)
	if err != nil || (mods == 0 && vk != keymap.VKPrintScreen && (vk < 0x70 || vk > 0x7b)) {
		return fmt.Errorf("请使用组合键，或单独使用 F1 至 F12、PrintScreen")
	}
	om, ov, oe := keymap.ParseCombo(other)
	if oe == nil && mods == om && vk == ov {
		return errors.New("与另一个 WinKit 全局快捷键冲突，请更换组合键")
	}
	return nil
}

func (a *winKitApp) bindCaptureShortcut(sc string, keys shortcutRegistry) error {
	return a.bindShortcut(sc, true, true, keys)
}

// Reserve both saved and currently active combinations, including fallbacks.
// Release the old binding only after the new preference is safely on disk.
func (a *winKitApp) bindShortcut(sc string, capture, save bool, keys shortcutRegistry) error {
	a.shortcutMu.Lock()
	defer a.shortcutMu.Unlock()
	preferred, reserved := a.store.Shortcuts()
	a.mu.RLock()
	active, other := a.activeShortcut, a.activeCapture
	a.mu.RUnlock()
	fn := a.togglePalette
	if capture {
		active, other = other, active
		preferred, reserved = reserved, preferred
		fn = func() { startCapture(false) }
	}
	if err := checkShortcut(sc, reserved); err != nil {
		return err
	}
	if other != "" && other != reserved {
		if err := checkShortcut(sc, other); err != nil {
			return err
		}
	}
	if active != sc {
		if err := keys.Register(sc, fn); err != nil {
			return fmt.Errorf("%s 已被占用或系统不支持，请更换快捷键或释放后重试", sc)
		}
	}
	if save && preferred != sc {
		if _, err := a.store.Update(func(s *config.Settings) {
			if capture {
				s.CaptureShortcut = sc
			} else {
				s.PaletteShortcut = sc
			}
		}); err != nil {
			if active != sc {
				keys.Unregister(sc)
			}
			return fmt.Errorf("保存快捷键失败：%w", err)
		}
	}
	if active != "" && active != sc {
		keys.Unregister(active)
	}
	a.mu.Lock()
	if capture {
		a.activeCapture = sc
	} else {
		a.activeShortcut = sc
	}
	a.mu.Unlock()
	return nil
}

// SetTheme switches between "system", "light", and "dark".
func (AppService) SetTheme(theme string) (OverviewState, error) {
	if theme != "light" && theme != "dark" {
		theme = "system"
	}
	if _, err := app.store.Update(func(s *config.Settings) { s.Theme = theme }); err != nil {
		return AppService{}.GetOverview(), err
	}
	switch theme {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
	return AppService{}.GetOverview(), nil
}

// SetOpenAtLogin enables or disables starting WinKit when Windows signs in.
func (AppService) SetOpenAtLogin(enabled bool) (OverviewState, error) {
	err := mygo.App.SetOpenAtLogin(enabled)
	mygo.RunOnMain(app.syncTrayMenu)
	return AppService{}.GetOverview(), err
}

func (AppService) SetSilentAtLogin(enabled bool) (OverviewState, error) {
	_, err := app.store.Update(func(s *config.Settings) { s.SilentAtLogin = enabled })
	return AppService{}.GetOverview(), err
}

// SetUninstallerPrefs updates uninstaller preference flags.
func (AppService) SetUninstallerPrefs(showSystem bool, trashLeftovers bool) (OverviewState, error) {
	_, err := app.store.Update(func(s *config.Settings) {
		s.ShowSystemApps = showSystem
		s.TrashLeftovers = trashLeftovers
	})
	return AppService{}.GetOverview(), err
}

// OpenPalette displays the floating Quick Launch panel.
func (AppService) OpenPalette() {
	app.showPalette()
}

// HidePalette hides the floating Quick Launch panel.
func (AppService) HidePalette() {
	app.hidePalette()
}

// ShowMainWindow brings the main WinKit window to front on the requested tab.
func (AppService) ShowMainWindow(tab string, search string) {
	app.openMainWindow(tab, search)
}

// Manual, persistent elevation is available only from the tray.
func relaunchAsAdmin() error {
	if sysutil.IsElevated() {
		return nil
	}
	if !app.restarting.CompareAndSwap(false, true) {
		return fmt.Errorf("正在以管理员身份重启，请稍候")
	}
	// Keep the current session usable until Windows accepts the UAC prompt.
	// The normal quit handler stops the keyboard hook.
	if err := sysutil.RelaunchAsAdmin(""); err != nil {
		app.restarting.Store(false)
		return err
	}
	mygo.App.Quit()
	return nil
}

// OpenDataDir opens WinKit's configuration and backup directory in Explorer.
func (AppService) OpenDataDir() error {
	return mygo.Shell.OpenPath(app.store.Dir())
}

// OptimizationService reads and changes local Windows settings.
type OptimizationService struct{}

func (OptimizationService) GetState() optimization.State {
	return optimization.Read()
}

func (OptimizationService) SetEnabled(id string, enabled bool) (optimization.State, error) {
	state, err := optimization.Change(id, enabled)
	if !errors.Is(err, optimization.ErrAdminRequired) {
		return state, err
	}
	if _, err = runAdminTask(adminTask{Action: "setting", ID: id, Enabled: enabled}); err != nil {
		return state, err
	}
	return optimization.Read(), nil
}

func (OptimizationService) GetExplorer() optimization.ExplorerState {
	return optimization.ReadExplorer()
}

func (OptimizationService) SetExplorer(id string, index int) (optimization.ExplorerState, error) {
	state, err := optimization.ChangeExplorer(id, index)
	if !errors.Is(err, optimization.ErrAdminRequired) {
		return state, err
	}
	if _, err = runAdminTask(adminTask{Action: "restoreIcon", ID: id}); err != nil {
		return state, err
	}
	return optimization.ReadExplorer(), nil
}

func (OptimizationService) Restore(id string) error {
	err := optimization.Restore(id)
	if errors.Is(err, optimization.ErrAdminRequired) {
		_, err = runAdminTask(adminTask{Action: "restoreSetting", ID: id})
	}
	return err
}

func (OptimizationService) ExplorerAction(id string) error {
	return optimization.ExplorerAction(id)
}

func (OptimizationService) OpenWidgetStore() error {
	if err := mygo.Shell.OpenExternal("ms-windows-store://pdp/?ProductId=9MSSGKG348SP"); err != nil {
		return mygo.Shell.OpenExternal("https://apps.microsoft.com/detail/9mssgkg348sp")
	}
	return nil
}

func (OptimizationService) OpenWidgetPolicy() error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	file := filepath.Join(dir, "gpedit.msc")
	if _, err := os.Stat(file); err != nil {
		return fmt.Errorf("此版本没有本地组策略编辑器，请联系设备管理员")
	}
	return mygo.Shell.OpenPath(file)
}

func (OptimizationService) OpenUpdates() error {
	return mygo.Shell.OpenExternal("ms-settings:windowsupdate")
}

func (OptimizationService) OpenSmartAppControl() error {
	if err := mygo.Shell.OpenExternal("windowsdefender://appbrowser"); err != nil {
		return mygo.Shell.OpenExternal("ms-settings:windowsdefender")
	}
	return nil
}

// PaletteService powers the floating Quick Launch panel.
type PaletteService struct{}

// Search returns ranked Quick Launch results for query.
func (PaletteService) Search(query string) palette.SearchResult {
	pinned, recent := app.store.LauncherApps()
	return app.paletteEngine.Results(query, pinned, recent)
}

// Execute runs the chosen Quick Launch result.
func (PaletteService) Execute(item palette.ResultItem) (string, error) {
	message, err := app.paletteEngine.Execute(item)
	if err == nil && item.Kind == palette.KindApp {
		_, _ = app.store.Update(func(s *config.Settings) { s.RecentApps = promote(s.RecentApps, item.Payload, 10) })
	}
	return message, err
}

// GetIcon returns a base64 PNG data URI for an app path.
func (PaletteService) GetIcon(path string) string {
	return app.paletteEngine.GetIcon(path)
}

// Refresh triggers an asynchronous reload of installed apps.
func (PaletteService) Refresh() {
	app.paletteEngine.RefreshApps()
}

// KeymapService manages Keyboard Manager rules and hook state.
type KeymapService struct{}

// GetState returns the current Keyboard Manager status and all rules.
func (KeymapService) GetState() KeymapState {
	cfg := app.store.Get()
	return KeymapState{
		Status:         app.keymapEngine.Status(),
		KeyRemaps:      cfg.KeyRemaps,
		ShortcutRemaps: cfg.ShortcutRemaps,
	}
}

// GetKeyOptions returns all supported virtual key choices for pickers.
func (KeymapService) GetKeyOptions() []keymap.KeyOption {
	return keymap.AllKeyOptions()
}

func (a *winKitApp) applyKeymap(cfg config.Settings) error {
	return a.keymapEngine.Apply(cfg.KeymapEnabled, cfg.KeyRemaps, cfg.ShortcutRemaps)
}

func changeKeymap(change func(*config.Settings)) (KeymapState, error) {
	_, err := app.store.UpdateApplied(change, app.applyKeymap)
	mygo.RunOnMain(app.syncTrayMenu)
	KeymapChanged.Broadcast(app.keymapEngine.Status())
	return KeymapService{}.GetState(), err
}

// SetEnabled turns the global low-level keyboard remapping engine on or off.
func (KeymapService) SetEnabled(enabled bool) (KeymapState, error) {
	return changeKeymap(func(s *config.Settings) {
		s.KeymapEnabled = enabled
	})
}

// SaveKeyRemap adds or updates a single-key remap rule.
func (KeymapService) SaveKeyRemap(rule config.KeyRemap) (KeymapState, error) {
	if err := keymap.ValidateKeyRemap(rule); err != nil {
		return KeymapService{}.GetState(), err
	}
	if rule.ID == "" {
		rule.ID = newRuleID("k")
	}
	return changeKeymap(func(s *config.Settings) {
		for i := range s.KeyRemaps {
			if s.KeyRemaps[i].ID == rule.ID {
				s.KeyRemaps[i] = rule
				return
			}
		}
		s.KeyRemaps = append(s.KeyRemaps, rule)
	})
}

// DeleteKeyRemap removes a single-key remap rule by ID.
func (KeymapService) DeleteKeyRemap(id string) (KeymapState, error) {
	return changeKeymap(func(s *config.Settings) {
		out := s.KeyRemaps[:0]
		for _, r := range s.KeyRemaps {
			if r.ID != id {
				out = append(out, r)
			}
		}
		s.KeyRemaps = out
	})
}

// ToggleKeyRemap enables or disables one single-key rule.
func (KeymapService) ToggleKeyRemap(id string, enabled bool) (KeymapState, error) {
	return changeKeymap(func(s *config.Settings) {
		for i := range s.KeyRemaps {
			if s.KeyRemaps[i].ID == id {
				s.KeyRemaps[i].Enabled = enabled
				break
			}
		}
	})
}

// SaveShortcutRemap adds or updates a shortcut remap rule.
func (KeymapService) SaveShortcutRemap(rule config.ShortcutRemap) (KeymapState, error) {
	if err := keymap.ValidateShortcutRemap(rule); err != nil {
		return KeymapService{}.GetState(), err
	}
	if rule.ID == "" {
		rule.ID = newRuleID("s")
	}
	return changeKeymap(func(s *config.Settings) {
		for i := range s.ShortcutRemaps {
			if s.ShortcutRemaps[i].ID == rule.ID {
				s.ShortcutRemaps[i] = rule
				return
			}
		}
		s.ShortcutRemaps = append(s.ShortcutRemaps, rule)
	})
}

// DeleteShortcutRemap removes a shortcut remap rule by ID.
func (KeymapService) DeleteShortcutRemap(id string) (KeymapState, error) {
	return changeKeymap(func(s *config.Settings) {
		out := s.ShortcutRemaps[:0]
		for _, r := range s.ShortcutRemaps {
			if r.ID != id {
				out = append(out, r)
			}
		}
		s.ShortcutRemaps = out
	})
}

// ToggleShortcutRemap enables or disables one shortcut rule.
func (KeymapService) ToggleShortcutRemap(id string, enabled bool) (KeymapState, error) {
	return changeKeymap(func(s *config.Settings) {
		for i := range s.ShortcutRemaps {
			if s.ShortcutRemaps[i].ID == id {
				s.ShortcutRemaps[i].Enabled = enabled
				break
			}
		}
	})
}

// AddPreset inserts a popular ready-made remap rule.
func (KeymapService) AddPreset(presetID string) (KeymapState, error) {
	switch presetID {
	case "caps-to-esc":
		return KeymapService{}.SaveKeyRemap(config.KeyRemap{
			Enabled: true, FromKey: "CapsLock", ToKey: "Esc", Note: "Caps Lock → Esc（Vim/开发常用）",
		})
	case "caps-to-ctrl":
		return KeymapService{}.SaveKeyRemap(config.KeyRemap{
			Enabled: true, FromKey: "CapsLock", ToKey: "LCtrl", Note: "Caps Lock → Left Ctrl",
		})
	case "prtsc-to-snip":
		return KeymapService{}.SaveShortcutRemap(config.ShortcutRemap{
			Enabled: true, FromCombo: "Alt+A", ToCombo: "Win+Shift+S", Note: "Alt+A → 系统截图工具",
		})
	default:
		return KeymapService{}.GetState(), fmt.Errorf("未知预设: %s", presetID)
	}
}

// UninstallerService powers the Geek Uninstaller-style Deep Uninstaller module.
type UninstallerService struct{}

// ListWin32 returns installed Win32 desktop applications.
func (UninstallerService) ListWin32(includeSystem bool) ([]uninstaller.AppEntry, error) {
	return uninstaller.ListWin32Apps(includeSystem)
}

// ListUWP returns installed Microsoft Store (UWP/AppX) applications.
func (UninstallerService) ListUWP(includeSystem bool) ([]uninstaller.AppEntry, error) {
	return uninstaller.ListUWPApps(includeSystem)
}

// GetAppIcon extracts and caches an application's icon as a PNG data URI.
func (UninstallerService) GetAppIcon(iconPath string) string {
	return app.paletteEngine.GetIcon(iconPath)
}

// Uninstall runs an application's uninstaller and automatically scans for leftovers afterwards.
func (UninstallerService) Uninstall(entry uninstaller.AppEntry, quiet bool) (uninstaller.ScanResult, error) {
	entry, err := uninstaller.LookupApp(entry.Kind, entry.ID)
	if err != nil {
		return uninstaller.ScanResult{}, err
	}
	if err := uninstaller.RunUninstall(entry, quiet); err != nil {
		return uninstaller.ScanResult{}, err
	}
	scan := uninstaller.ScanLeftovers(entry)
	app.scanMu.Lock()
	app.pendingScan = scan
	app.scanMu.Unlock()
	return scan, nil
}

// The WebView selects IDs only. Resolve paths and sizes from the actual scan.
func (UninstallerService) CleanLeftovers(ids []string, recycle bool) (uninstaller.CleanResult, error) {
	app.scanMu.Lock()
	defer app.scanMu.Unlock()
	req, err := uninstaller.Selection(app.pendingScan, ids, recycle)
	if err != nil {
		return uninstaller.CleanResult{}, err
	}
	result, err := cleanSelected(req)
	if err == nil {
		app.pendingScan = uninstaller.ScanResult{}
	}
	return result, err
}

// ForceRemove only removes the listing. The program may still be installed.
func (UninstallerService) ForceRemove(entry uninstaller.AppEntry) error {
	current, err := uninstaller.LookupApp(uninstaller.KindWin32, entry.ID)
	if err != nil {
		return err
	}
	result, err := cleanSelected(uninstaller.CleanRequest{
		AppName: current.Name,
		Items:   []uninstaller.LeftoverItem{{Kind: uninstaller.LeftoverRegistry, Path: current.RegistryPath, RegistryView: current.RegistryView, Selected: true}},
	})
	if err != nil {
		return err
	}
	if len(result.Errors) > 0 {
		return errors.New(result.Errors[0].Error)
	}
	return nil
}

// OpenInstallDir opens the app's install location in File Explorer.
func (UninstallerService) OpenInstallDir(path string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("未记录安装目录")
	}
	return mygo.Shell.OpenPath(path)
}

// OpenRegistryKey opens Windows Registry Editor directly at the app's Uninstall key.
func (UninstallerService) OpenRegistryKey(regPath string) error {
	if strings.TrimSpace(regPath) == "" {
		return fmt.Errorf("该应用没有关联的注册表路径")
	}
	return sysutil.OpenRegeditAtKey(regPath)
}

// OpenBackupDir opens a leftover registry backup folder in Explorer.
func (UninstallerService) OpenBackupDir(path string) error {
	if strings.TrimSpace(path) == "" {
		return mygo.Shell.OpenPath(filepath.Join(app.store.Dir(), "backups"))
	}
	return mygo.Shell.OpenPath(path)
}

// ---- App Lifecycle & Windows ----

func (a *winKitApp) ready(relaunched bool) {
	dataDir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil || dataDir == "" {
		dataDir = filepath.Join(os.Getenv("APPDATA"), "WinKit")
	}
	a.store = config.NewStore(dataDir)
	go cleanRecordings(recordingTempDir(), time.Now().Add(-24*time.Hour))
	cfg := a.store.Get()
	applyPopups()
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		subscription.stop()
		modelPrefetch.Cancel()
		_ = management.ApplyPopups(config.Settings{}, nil)
	})

	// Apply saved theme
	switch cfg.Theme {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}

	a.keymapEngine.OnCapture = func() { startCapture(false) }
	// Initialize Quick Launch engine
	a.paletteEngine = palette.NewEngine(palette.Callbacks{
		Indexed: func() {
			mygo.RunOnMain(func() {
				if !a.quitting && a.panelWin != nil && a.panelWin.IsVisible() {
					_ = PaletteIndexed.Emit(a.panelWin, a.paletteEngine.AppCount())
				}
			})
		},
		HidePanel: a.hidePalette,
		Launch:    a.launchTool,
	})

	// Start Keyboard Manager if enabled in config
	if cfg.KeymapEnabled {
		if err := a.applyKeymap(cfg); err != nil {
			log.Printf("keymap init: %v", err)
			// One retry after login. A user change always takes precedence.
			time.AfterFunc(3*time.Second, func() {
				mygo.RunOnMain(func() {
					if a.quitting || a.keymapEngine.Status().LastError == "" {
						return
					}
					if err := a.store.ApplyCurrent(a.applyKeymap); err != nil {
						log.Printf("keymap retry: %v", err)
					}
					a.syncTrayMenu()
					KeymapChanged.Broadcast(a.keymapEngine.Status())
				})
			})
		}
	}

	registerStartupShortcut(cfg.PaletteShortcut, a.registerPaletteShortcut)
	if err := a.bindCaptureShortcut(cfg.CaptureShortcut, mygo.GlobalShortcut); err != nil {
		log.Printf("截图快捷键注册失败: %v", err)
	}
	a.setupTray()
	mygo.Screen.OnDisplaysChanged(a.displaysChanged)
	// Avoid creating a main WebView or update popup at login. If tray
	// creation fails, leave an accessible window instead.
	if !silentLaunch(mygo.App.WasOpenedAtLogin(), cfg.SilentAtLogin, relaunched, a.tray != nil) {
		tab, search := "", ""
		if file := unlockTarget(os.Args[1:]); file != "" {
			tab, search = "management", file
		} else if relaunched && sysutil.ReopensOptimization(os.Args[1:]) {
			tab = "optimization"
		}
		a.createMainWindow(tab, search, relaunched && sysutil.ReopensExplorer(os.Args[1:]))
	}
}

func silentLaunch(login, silent, relaunched, tray bool) bool {
	return login && silent && !relaunched && tray
}

func (a *winKitApp) createMainWindow(tab, search string, explorer bool) {
	a.startUpdates()
	if tab == "" {
		tab = a.resumeTab
	}
	a.resumeTab = ""
	a.mainLoaded = false
	// Keep local filenames out of the WebView URL and deliver them after the
	// main shell has subscribed to navigation events.
	if tab == "management" && filepath.IsAbs(search) {
		a.pendingNavigation = &NavPayload{Tab: tab, Search: search}
		search = "locks"
	}
	mainURL := "/"
	if tab != "" {
		query := url.Values{"tab": {tab}}
		if search != "" {
			query.Set("search", search)
		}
		if explorer {
			query.Set("section", "explorer")
		}
		mainURL += "?" + query.Encode()
	}
	area := usableArea(mygo.Screen.PrimaryDisplay().WorkArea)
	width, height := mainSize(area)
	a.mainWin = mygo.NewWindow(mygo.WindowOptions{
		Title:           "WinKit",
		TitleBarStyle:   mygo.TitleBarHidden,
		TitleBarHeight:  42,
		Transparent:     true,
		Vibrancy:        mygo.VibrancyMica,
		Width:           width,
		Height:          height,
		MinWidth:        min(mainMinWidth, area.Width),
		MinHeight:       min(mainMinHeight, area.Height),
		StateKey:        "main",
		BackgroundColor: "light-dark(#f3f3f3, #202020)",
		URL:             mainURL,
	})
	w := a.mainWin
	w.Page().OnDidFinishLoad(func() {
		if w != a.mainWin || a.quitting {
			return
		}
		a.mainLoaded = true
		if nav := a.pendingNavigation; nav != nil {
			a.pendingNavigation = nil
			_ = NavigateTab.Emit(a.mainWin, *nav)
		}
	})
	w.SetIcon(buildAppIcon(64))
	w.OnShow(func() {
		a.cancelMainIdle()
		fitMain(w)
	})
	w.OnRestore(func() { fitMain(w) })
	fitMain(w)
	w.OnClose(func(e *mygo.CloseEvent) {
		if a.quitting {
			return
		}
		e.PreventDefault()
		w.Hide()
		if a.tray != nil {
			a.armMainIdle(w, 5*time.Minute)
		}
	})

	off := updater.OnChange(func() {
		if !a.quitting && a.mainWin == w && !w.IsDestroyed() {
			_ = UpdatesChanged.Emit(a.mainWin, updatePreferences())
		}
	})
	w.OnClosed(func() {
		off()
		if a.mainWin == w {
			a.cancelMainIdle()
			a.mainWin = nil
			a.mainLoaded = false
			a.pendingNavigation = nil
		}
	})
}

func (a *winKitApp) cancelMainIdle() {
	if a.mainIdle != nil {
		a.mainIdle.Stop()
		a.mainIdle = nil
	}
}

// Only a deliberate close-to-tray starts this timer. Hiding for capture
// must never destroy the window that the capture session will restore.
func (a *winKitApp) armMainIdle(w *mygo.Window, delay time.Duration) {
	a.cancelMainIdle()
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		mygo.RunOnMain(func() {
			if a.quitting || a.mainIdle != timer || w != a.mainWin || w.IsVisible() {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			// Retain open editors and pending uninstall results, and never
			// persist search terms or filenames in the navigation state.
			tab, err := w.Page().EvalContext(ctx, `document.querySelector('dialog[open], [data-keep-window], [inert]') ? null :
                document.querySelector('.nav-item[aria-current="page"]')?.dataset.tab`)
			if a.quitting || a.mainIdle != timer || w != a.mainWin || w.IsVisible() {
				return
			}
			if err != nil || tab == nil {
				a.armMainIdle(w, 5*time.Minute)
				return
			}
			a.resumeTab, _ = tab.(string)
			a.mainIdle = nil
			w.Destroy()
		})
	})
	a.mainIdle = timer
}

// A conflict should not replace the saved preference on the next launch.
func registerStartupShortcut(preferred string, register func(string) error) {
	seen := make(map[string]bool)
	for _, sc := range []string{preferred, config.DefaultPaletteShortcut, "Alt+Shift+Space", "Ctrl+Alt+Space"} {
		if sc == "" || seen[sc] {
			continue
		}
		seen[sc] = true
		if register(sc) == nil {
			return
		}
	}
}

func (a *winKitApp) registerPaletteShortcut(sc string) error {
	return a.bindShortcut(sc, false, false, mygo.GlobalShortcut)
}

func (a *winKitApp) createPalette(bounds mygo.Rectangle) {
	// Create the hidden launcher with a single native rounded edge.
	a.panelWin = mygo.NewWindow(mygo.WindowOptions{
		Title:           "WinKit 快速启动",
		Panel:           true,
		Hidden:          true,
		Frameless:       true,
		CornerRadius:    8, // DWM owns the outer clip, including at fractional DPI.
		Width:           bounds.Width,
		Height:          bounds.Height,
		DisableResize:   true,
		BackgroundColor: "light-dark(#fbfcff, #191e29)",
		URL:             "/?mode=palette",
	})
	sysutil.HideWindowBorder(a.panelWin.NativeHandle())
	a.panelWin.OnClose(func(e *mygo.CloseEvent) {
		if a.quitting {
			return
		}
		e.PreventDefault()
		a.parkPalette()
	})
	a.panelWin.OnBlur(func() {
		a.parkPalette()
	})

}
func (a *winKitApp) parkPalette() {
	w := a.panelWin
	if w == nil || a.quitting {
		return
	}
	if w.IsVisible() {
		w.Hide()
	}
	if a.panelIdle != nil {
		a.panelIdle.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(5*time.Minute, func() {
		mygo.RunOnMain(func() {
			if !a.quitting && a.panelIdle == timer && a.panelWin == w && !w.IsVisible() {
				a.panelWin = nil
				a.panelIdle = nil
				w.Destroy()
			}
		})
	})
	a.panelIdle = timer
}
func (a *winKitApp) togglePalette() {
	if a.panelWin != nil && a.panelWin.IsVisible() {
		a.parkPalette()
	} else {
		a.showPalette()
	}
}

func (a *winKitApp) showPalette() { mygo.RunOnMain(a.presentPalette) }
func (a *winKitApp) presentPalette() {
	if a.quitting {
		return
	}
	if a.panelIdle != nil {
		a.panelIdle.Stop()
		a.panelIdle = nil
	}
	a.paletteEngine.EnsureApps()
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	bounds := launcherBounds(d.WorkArea)
	if a.panelWin == nil {
		a.createPalette(bounds)
	}
	a.panelWin.SetBounds(bounds)
	a.panelWin.Show()
	a.panelWin.Focus()
	_ = PaletteOpened.Emit(a.panelWin, true)
}

func (a *winKitApp) hidePalette() {
	mygo.RunOnMain(func() {
		if a.panelWin != nil {
			a.parkPalette()
		}
	})
}

func (a *winKitApp) openMainWindow(tab string, search string) {
	mygo.RunOnMain(func() {
		if a.quitting {
			return
		}
		a.cancelMainIdle()
		if a.mainWin == nil {
			a.createMainWindow(tab, search, false)
			return
		}
		if a.mainWin.IsMinimized() {
			a.mainWin.Restore()
		}
		a.mainWin.Show()
		a.mainWin.Focus()
		if tab != "" {
			nav := NavPayload{Tab: tab, Search: search}
			if !a.mainLoaded {
				a.pendingNavigation = &nav
				return
			}
			_ = NavigateTab.Emit(a.mainWin, nav)
		}
	})
}

func (a *winKitApp) setupTray() {
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		a.cancelMainIdle()
		a.paletteEngine.Close()
		a.keymapEngine.Stop()
		if a.tray != nil {
			a.tray.Destroy()
		}
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "winkit-tray",
		Icon:    buildAppIcon(32),
		ToolTip: "WinKit — Windows 轻量效率工具",
	})
	if err != nil {
		log.Printf("tray init: %v", err)
		return
	}
	a.tray = tray
	a.syncTrayMenu()
	tray.OnClick(func() {
		a.openMainWindow("", "")
	})
}

func (a *winKitApp) syncTrayMenu() {
	if a.tray == nil {
		return
	}
	a.mu.RLock()
	activeShortcut := a.activeShortcut
	activeCapture := a.activeCapture
	a.mu.RUnlock()
	items := []*mygo.MenuItem{
		{
			Label:       "快速启动",
			Accelerator: activeShortcut,
			Click:       func(*mygo.MenuItem, *mygo.Window) { a.showPalette() },
		},
		{
			Label:       "截图与录屏",
			Accelerator: activeCapture,
			Click:       func(*mygo.MenuItem, *mygo.Window) { startCapture(false) },
		},
		{
			Label: "选取弹窗拦截…",
			Click: func(*mygo.MenuItem, *mygo.Window) { _ = startOverlay(true, true) },
		},
		{
			Label: "打开 WinKit 主界面",
			Click: func(*mygo.MenuItem, *mygo.Window) { a.openMainWindow("overview", "") },
		},
		mygo.Separator(),
		{
			ID:      "keymap-toggle",
			Label:   "启用键盘映射",
			Type:    mygo.MenuItemCheckbox,
			Checked: a.keymapEngine.Status().Enabled,
			Click: func(it *mygo.MenuItem, _ *mygo.Window) {
				enabled := it.Checked
				go func() { _, _ = KeymapService{}.SetEnabled(enabled) }()
			},
		},
		{
			Label: "深度卸载器",
			Click: func(*mygo.MenuItem, *mygo.Window) { a.openMainWindow("uninstaller", "") },
		},
		mygo.Separator(),
		{
			Label: "系统管理",
			Click: func(*mygo.MenuItem, *mygo.Window) { a.openMainWindow("management", "") },
		},
		{
			Label: "优化设置",
			Click: func(*mygo.MenuItem, *mygo.Window) { a.openMainWindow("optimization", "") },
		},
		{
			ID:      "login-toggle",
			Label:   "开机自动启动",
			Type:    mygo.MenuItemCheckbox,
			Checked: mygo.App.OpenAtLogin(),
			Click: func(it *mygo.MenuItem, _ *mygo.Window) {
				if err := mygo.App.SetOpenAtLogin(it.Checked); err != nil {
					it.Checked = !it.Checked
				}
				if a.mainWin != nil {
					_ = LoginChanged.Emit(a.mainWin, mygo.App.OpenAtLogin())
				}
			},
		},
	}
	if !sysutil.IsElevated() {
		items = append(items, &mygo.MenuItem{
			Label: "以管理员身份重启",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				go func() { _ = relaunchAsAdmin() }()
			},
		})
	}
	items = append(items, mygo.Separator(), &mygo.MenuItem{
		Label: "检查更新…",
		Click: func(*mygo.MenuItem, *mygo.Window) { AppService{}.CheckForUpdates() },
	}, &mygo.MenuItem{Label: "退出 WinKit", Role: mygo.RoleQuit})

	a.trayMenu = mygo.NewMenu(items)
	a.tray.SetMenu(a.trayMenu)
}

func newRuleID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

// buildAppIcon procedurally renders a crisp Win11 Fluent rounded-square app icon PNG.
func buildAppIcon(size int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	radius := float64(size) * 0.24
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			if !insideRoundedRect(fx, fy, float64(size), float64(size), radius) {
				continue
			}
			// Win11 Fluent Azure gradient (#0078D4 -> #4CC2FF)
			t := (fx + fy) / (2 * float64(size))
			r := uint8(0 + t*76)
			g := uint8(103 + t*91)
			b := uint8(192 + t*63)
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
		}
	}

	// Draw crisp white "W" / command bolt glyph in the center
	cx, cy := float64(size)/2, float64(size)/2
	stroke := math.Max(1.6, float64(size)*0.085)
	segs := [][4]float64{
		{cx - float64(size)*0.24, cy - float64(size)*0.18, cx - float64(size)*0.13, cy + float64(size)*0.19},
		{cx - float64(size)*0.13, cy + float64(size)*0.19, cx, cy - float64(size)*0.04},
		{cx, cy - float64(size)*0.04, cx + float64(size)*0.13, cy + float64(size)*0.19},
		{cx + float64(size)*0.13, cy + float64(size)*0.19, cx + float64(size)*0.24, cy - float64(size)*0.18},
	}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			minD := 1e9
			for _, s := range segs {
				if d := distToSegment(fx, fy, s[0], s[1], s[2], s[3]); d < minD {
					minD = d
				}
			}
			if minD <= stroke {
				alpha := uint8(255)
				if minD > stroke-1.0 {
					alpha = uint8(math.Max(0, (stroke-minD)*255))
				}
				if alpha > 20 {
					bg := img.NRGBAAt(x, y)
					a := float64(alpha) / 255.0
					img.SetNRGBA(x, y, color.NRGBA{
						R: uint8(float64(bg.R)*(1-a) + 255*a),
						G: uint8(float64(bg.G)*(1-a) + 255*a),
						B: uint8(float64(bg.B)*(1-a) + 255*a),
						A: 255,
					})
				}
			}
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func insideRoundedRect(x, y, w, h, r float64) bool {
	if x < r && y < r {
		return math.Hypot(x-r, y-r) <= r
	}
	if x > w-r && y < r {
		return math.Hypot(x-(w-r), y-r) <= r
	}
	if x < r && y > h-r {
		return math.Hypot(x-r, y-(h-r)) <= r
	}
	if x > w-r && y > h-r {
		return math.Hypot(x-(w-r), y-(h-r)) <= r
	}
	return true
}

func distToSegment(px, py, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return math.Hypot(px-x1, py-y1)
	}
	t := math.Max(0, math.Min(1, ((px-x1)*dx+(py-y1)*dy)/l2))
	return math.Hypot(px-(x1+t*dx), py-(y1+t*dy))
}

const loginMarker = "--winkit-login"

func claimInstance(args []string) (primary, relaunched bool) {
	if os.Getenv("MYGO_GENERATE") != "" {
		return true, false
	}
	relaunched, err := sysutil.WaitForRelaunch(args)
	if err != nil {
		// Fall back to the normal single-instance check, never bypass it.
		log.Printf("admin restart: %v", err)
	}
	return mygo.App.RequestSingleInstanceLock(), relaunched
}

func main() {
	if len(os.Args) > 1 && strings.HasPrefix(os.Args[1], sysutil.TaskFlag) {
		if len(os.Args) == 2 && sysutil.IsElevated() {
			serveAdminTask(strings.TrimPrefix(os.Args[1], sysutil.TaskFlag))
		}
		return
	}
	mygo.App.SetName("WinKit")
	plugin := updater.New(updater.Options{
		Language: "zh-Hans",
		Strings: map[string]updater.Strings{
			"zh-Hans": {CheckError: "无法获取 WinKit 更新清单，请检查 GitHub 连接或稍后重试。"},
		},
	})
	// Register the WebView service before App.Run. Start the plugin's background
	// timer only when a user opens the main window or explicitly checks updates.
	setup := plugin.Setup
	plugin.Setup = nil
	mygo.Use(plugin)
	app.startUpdates = sync.OnceFunc(func() {
		if err := setup(); err != nil {
			panic(err)
		}
	})
	mygo.Bind(AppService{})
	if err := mygo.Protocol.HandleFunc("winkitclip", serveRecording); err != nil {
		log.Fatal(err)
	}
	if err := mygo.Protocol.HandleFunc("winkitmodel", serveModel); err != nil {
		log.Fatal(err)
	}
	mygo.Bind(CaptureService{})
	mygo.Bind(PaletteService{})
	mygo.Bind(KeymapService{})
	mygo.Bind(UninstallerService{})
	mygo.Bind(OptimizationService{})
	mygo.Bind(ManagementService{})
	mygo.Bind(PopupService{})

	// Initialize the store and tray before any queued second-instance callbacks.
	var relaunched bool
	mygo.App.WhenReady(func() { app.ready(relaunched) })

	// MyGo strips its login flag before main. Preserve the launch reason in
	// the copy of os.Args forwarded by the single-instance lock.
	originalArgs := os.Args
	if mygo.App.WasOpenedAtLogin() {
		os.Args = append(os.Args, loginMarker)
	}
	primary, relaunched := claimInstance(os.Args[1:])
	os.Args = originalArgs
	if !primary {
		return
	}

	mygo.App.OnWindowAllClosed(func() {}) // Stay alive in Windows system tray
	mygo.App.OnSecondInstance(func(args []string, _ string) {
		if len(args) > 0 && args[len(args)-1] == loginMarker && app.store.Get().SilentAtLogin {
			return
		}
		if file := unlockTarget(args); file != "" {
			app.openMainWindow("management", file)
			return
		}
		app.openMainWindow("", "")
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		app.quitting = true
	})
	mygo.App.OnQuitCanceled(func() {
		app.quitting = false
		app.restarting.Store(false)
	})

	defer captureCleanup.Wait()
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
