package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"winkit/internal/safefile"
)

const DefaultPaletteShortcut = "Alt+Space"
const DefaultCaptureShortcut = "Ctrl+Alt+A"

// KeyRemap maps a single virtual key to another key (optionally scoped to an app).
type KeyRemap struct {
	ID        string `json:"id"`
	Enabled   bool   `json:"enabled"`
	FromKey   string `json:"fromKey"`
	ToKey     string `json:"toKey"`
	TargetApp string `json:"targetApp,omitempty"` // e.g. "notepad.exe", empty = global
	Note      string `json:"note,omitempty"`
}

// ShortcutRemap maps a modifier+key combination to another shortcut (optionally scoped to an app).
type ShortcutRemap struct {
	ID        string `json:"id"`
	Enabled   bool   `json:"enabled"`
	FromCombo string `json:"fromCombo"` // e.g. "Ctrl+Alt+C"
	ToCombo   string `json:"toCombo"`   // e.g. "Win+Shift+S"
	TargetApp string `json:"targetApp,omitempty"`
	Note      string `json:"note,omitempty"`
}

// PopupRule describes one explicitly selected, non-modal popup.
type PopupRule struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
	Path    string `json:"path"`
	Class   string `json:"class"`
	Title   string `json:"title"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
}

// Settings holds all persisted WinKit preferences.
type Settings struct {
	QuickNotepad3   bool            `json:"quickNotepad3,omitempty"`
	PinnedApps      []string        `json:"pinnedApps,omitempty"`
	RecentApps      []string        `json:"recentApps,omitempty"`
	PopupAllow      []string        `json:"popupAllow,omitempty"`
	PopupCommunity  bool            `json:"popupCommunity"`
	PopupEnabled    bool            `json:"popupEnabled"`
	PopupRules      []PopupRule     `json:"popupRules"`
	SilentAtLogin   bool            `json:"silentAtLogin"`
	CaptureShortcut string          `json:"captureShortcut"`
	PaletteShortcut string          `json:"paletteShortcut"`
	Theme           string          `json:"theme"` // "system" | "light" | "dark"
	KeymapEnabled   bool            `json:"keymapEnabled"`
	KeyRemaps       []KeyRemap      `json:"keyRemaps"`
	ShortcutRemaps  []ShortcutRemap `json:"shortcutRemaps"`
	ShowSystemApps  bool            `json:"showSystemApps"`
	TrashLeftovers  bool            `json:"trashLeftovers"` // send residual files to Recycle Bin by default
}

// DefaultSettings returns sane initial settings.
func DefaultSettings() Settings {
	return Settings{
		SilentAtLogin:   true,
		PaletteShortcut: DefaultPaletteShortcut,
		CaptureShortcut: DefaultCaptureShortcut,
		Theme:           "system",
		KeymapEnabled:   false,
		KeyRemaps:       []KeyRemap{},
		ShortcutRemaps:  []ShortcutRemap{},
		ShowSystemApps:  false,
		TrashLeftovers:  true,
	}
}

// Store manages thread-safe loading and saving of Settings to disk.
type Store struct {
	mu       sync.RWMutex
	filePath string
	data     Settings
	original []byte
	loadErr  error
	notice   string
}

// NewStore opens or initializes a Store at dir/settings.json.
func NewStore(dir string) *Store {
	s := &Store{
		filePath: filepath.Join(dir, "settings.json"),
		data:     DefaultSettings(),
	}
	s.loadErr = s.load()
	return s
}

// Dir returns the directory containing the config file.
func (s *Store) Dir() string {
	return filepath.Dir(s.filePath)
}

// Notice explains recovery or read-only mode without exposing file contents.
func (s *Store) Notice() string {
	if s.loadErr != nil {
		return s.loadErr.Error()
	}
	return s.notice
}

// Called once before the store is shared. Never rotate invalid data into the backup.
func (s *Store) load() error {
	raw, err := os.ReadFile(s.filePath)
	if err == nil {
		if cfg, ok := decode(raw); ok {
			s.data, s.original = cfg, raw
			return nil
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("无法读取设置，已暂停保存。请检查目录权限后重启：%w", err)
	}
	backup, backupErr := os.ReadFile(s.filePath + ".bak")
	if os.IsNotExist(err) && os.IsNotExist(backupErr) {
		return nil
	}
	cfg, ok := decode(backup)
	if backupErr != nil || !ok {
		return errors.New("设置文件无法读取且没有可用备份，已暂停保存。请修复配置目录中的 settings.json 后重启")
	}
	if err == nil {
		damaged := s.filePath + ".corrupt-" + time.Now().Format("20060102-150405.000000000")
		if err := safefile.WriteBytes(damaged, raw); err != nil {
			return fmt.Errorf("无法保留损坏的配置，已暂停保存：%w", err)
		}
	}
	if err := safefile.WriteBytes(s.filePath, backup); err != nil {
		return fmt.Errorf("无法恢复配置，已暂停保存：%w", err)
	}
	s.data, s.original = cfg, backup
	s.notice = "已从 settings.json.bak 恢复设置，请核对最近的更改"
	return nil
}

func decode(raw []byte) (Settings, bool) {
	cfg := DefaultSettings()
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, &cfg) != nil {
		return Settings{}, false
	}
	if cfg.KeyRemaps == nil {
		cfg.KeyRemaps = []KeyRemap{}
	}
	if cfg.ShortcutRemaps == nil {
		cfg.ShortcutRemaps = []ShortcutRemap{}
	}
	if cfg.PaletteShortcut == "" {
		cfg.PaletteShortcut = DefaultPaletteShortcut
	}
	if cfg.CaptureShortcut == "" {
		cfg.CaptureShortcut = DefaultCaptureShortcut
	}
	if cfg.Theme == "" {
		cfg.Theme = "system"
	}
	return cfg, true
}

// Get returns a copy of the current settings.
func (s *Store) Get() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.data.clone()
}

func (settings Settings) clone() Settings {
	settings.PinnedApps = append([]string(nil), settings.PinnedApps...)
	settings.RecentApps = append([]string(nil), settings.RecentApps...)
	settings.PopupAllow = append([]string(nil), settings.PopupAllow...)
	settings.PopupRules = append([]PopupRule{}, settings.PopupRules...)
	settings.KeyRemaps = append([]KeyRemap{}, settings.KeyRemaps...)
	settings.ShortcutRemaps = append([]ShortcutRemap{}, settings.ShortcutRemaps...)
	return settings
}

// Update mutates settings atomically and writes them to disk.
func (s *Store) Update(fn func(*Settings)) (Settings, error) {
	return s.UpdateApplied(fn, nil)
}

// UpdateApplied serializes runtime changes with persistence. apply must not
// call back into the store. Reapply the old settings if either step fails.
func (s *Store) UpdateApplied(fn func(*Settings), apply func(Settings) error) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadErr != nil {
		return s.data.clone(), s.loadErr
	}
	next := s.data.clone()
	fn(&next)
	if next.KeyRemaps == nil {
		next.KeyRemaps = []KeyRemap{}
	}
	if next.ShortcutRemaps == nil {
		next.ShortcutRemaps = []ShortcutRemap{}
	}
	var err error
	if apply != nil {
		err = apply(next)
	}
	if err == nil {
		err = s.saveLocked(next)
	}
	if err != nil {
		if apply != nil {
			err = errors.Join(err, apply(s.data))
		}
		return s.data.clone(), err
	}
	s.data = next
	return next.clone(), nil
}

func (s *Store) saveLocked(next Settings) error {
	if err := os.MkdirAll(filepath.Dir(s.filePath), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if bytes.Equal(raw, s.original) {
		return nil
	}
	current, err := os.ReadFile(s.filePath)
	if !(os.IsNotExist(err) && s.original == nil) && (err != nil || !bytes.Equal(current, s.original)) {
		return errors.New("设置文件已在外部更改或无法读取，请检查后重启 WinKit")
	}
	previous := s.original
	if previous == nil {
		previous = raw
	}
	if err := safefile.WriteBytes(s.filePath+".bak", previous); err != nil {
		return fmt.Errorf("备份设置失败：%w", err)
	}
	if err := safefile.WriteBytes(s.filePath, raw); err != nil {
		if s.original == nil {
			_ = os.Remove(s.filePath + ".bak")
		}
		return err
	}
	s.original = raw
	return nil
}

// Shortcuts avoids copying rule lists for each startup fallback attempt.
func (s *Store) Shortcuts() (string, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data.PaletteShortcut, s.data.CaptureShortcut
}

// LauncherApps skips unrelated popup and keyboard rules on every keystroke.
func (s *Store) LauncherApps() ([]string, []string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]string(nil), s.data.PinnedApps...), append([]string(nil), s.data.RecentApps...)
}

// ApplyCurrent serializes startup recovery with concurrent preference changes.
func (s *Store) ApplyCurrent(apply func(Settings) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return apply(s.data.clone())
}
