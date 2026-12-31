package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

const DefaultPaletteShortcut = "Alt+Space"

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

// Settings holds all persisted WinKit preferences.
type Settings struct {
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
		PaletteShortcut: DefaultPaletteShortcut,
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
}

// NewStore opens or initializes a Store at dir/settings.json.
func NewStore(dir string) *Store {
	s := &Store{
		filePath: filepath.Join(dir, "settings.json"),
		data:     DefaultSettings(),
	}
	_ = s.Load()
	return s
}

// Dir returns the directory containing the config file.
func (s *Store) Dir() string {
	return filepath.Dir(s.filePath)
}

// Load reads settings from disk if present.
func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	raw, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	cfg := DefaultSettings()
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return err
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
	if cfg.Theme == "" {
		cfg.Theme = "system"
	}
	s.data = cfg
	return nil
}

// Get returns a copy of the current settings.
func (s *Store) Get() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cp := s.data
	cp.KeyRemaps = append([]KeyRemap{}, s.data.KeyRemaps...)
	cp.ShortcutRemaps = append([]ShortcutRemap{}, s.data.ShortcutRemaps...)
	return cp
}

// Update mutates settings atomically and writes them to disk.
func (s *Store) Update(fn func(*Settings)) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn(&s.data)
	if s.data.KeyRemaps == nil {
		s.data.KeyRemaps = []KeyRemap{}
	}
	if s.data.ShortcutRemaps == nil {
		s.data.ShortcutRemaps = []ShortcutRemap{}
	}
	if err := s.saveLocked(); err != nil {
		return s.data, err
	}
	cp := s.data
	cp.KeyRemaps = append([]KeyRemap{}, s.data.KeyRemaps...)
	cp.ShortcutRemaps = append([]ShortcutRemap{}, s.data.ShortcutRemaps...)
	return cp, nil
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.filePath), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.filePath)
}
