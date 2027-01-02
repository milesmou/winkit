package keymap

import (
	"fmt"
	"strings"
	"sync"

	"winkit/internal/config"
)

type compiledKeyRule struct {
	fromVK    uint32
	toVK      uint32
	targetApp string // lowercased exe name, empty = global
}

type compiledShortcutRule struct {
	fromMods  ModMask
	fromVK    uint32
	toMods    ModMask
	toVK      uint32
	targetApp string
}

// Status reports the live state of the Keyboard Manager engine.
type Status struct {
	Enabled             bool   `json:"enabled"`
	HookActive          bool   `json:"hookActive"`
	ActiveKeyRules      int    `json:"activeKeyRules"`
	ActiveShortcutRules int    `json:"activeShortcutRules"`
	LastError           string `json:"lastError,omitempty"`
}

// Engine manages compiled key/shortcut remap rules and the Windows hook lifecycle.
type Engine struct {
	applyMu       sync.Mutex
	OnCapture     func() // Set before starting the hook.
	mu            sync.RWMutex
	enabled       bool
	keyRules      []compiledKeyRule
	shortcutRules []compiledShortcutRule
	lastErr       string

	// hook runtime state (managed by hook_windows.go)
	hookMu       sync.Mutex
	hookRunning  bool
	hookThreadID uint32
	hookDone     chan struct{}
	sendCh       chan []winInput
	swallowUp    map[uint32]bool // protected by hook thread only
}

// NewEngine creates a Keyboard Manager engine.
func NewEngine() *Engine {
	return &Engine{
		swallowUp: make(map[uint32]bool),
	}
}

// The virtual action is target-only. A zero VK is never sent to Windows.
func keyTarget(name string) (uint32, bool) {
	if strings.EqualFold(strings.TrimSpace(name), captureAction) {
		return 0, true
	}
	return LookupVK(name)
}

func comboTarget(name string) (ModMask, uint32, error) {
	if strings.EqualFold(strings.TrimSpace(name), captureAction) {
		return 0, 0, nil
	}
	return ParseCombo(name)
}

// Apply compiles and activates rules from settings, starting or stopping the hook as needed.
func (e *Engine) Apply(enabled bool, keyRemaps []config.KeyRemap, shortcutRemaps []config.ShortcutRemap) error {
	e.applyMu.Lock()
	defer e.applyMu.Unlock()
	var ck []compiledKeyRule
	for _, r := range keyRemaps {
		if !r.Enabled {
			continue
		}
		fromVK, ok1 := LookupVK(r.FromKey)
		toVK, ok2 := keyTarget(r.ToKey)
		if !ok1 || !ok2 || fromVK == toVK {
			continue
		}
		ck = append(ck, compiledKeyRule{
			fromVK:    fromVK,
			toVK:      toVK,
			targetApp: strings.ToLower(strings.TrimSpace(r.TargetApp)),
		})
	}

	var cs []compiledShortcutRule
	for _, r := range shortcutRemaps {
		if !r.Enabled {
			continue
		}
		fm, fv, err1 := ParseCombo(r.FromCombo)
		tm, tv, err2 := comboTarget(r.ToCombo)
		if err1 != nil || err2 != nil {
			continue
		}
		if fm == tm && fv == tv {
			continue
		}
		cs = append(cs, compiledShortcutRule{
			fromMods:  fm,
			fromVK:    fv,
			toMods:    tm,
			toVK:      tv,
			targetApp: strings.ToLower(strings.TrimSpace(r.TargetApp)),
		})
	}

	e.mu.Lock()
	e.enabled = enabled
	e.keyRules = ck
	e.shortcutRules = cs
	e.lastErr = ""
	e.mu.Unlock()

	if enabled && (len(ck) > 0 || len(cs) > 0) {
		if err := e.startHook(); err != nil {
			e.mu.Lock()
			e.enabled = false
			e.lastErr = err.Error()
			e.mu.Unlock()
			return err
		}
	} else {
		e.stopHook()
	}
	return nil
}

// ValidateKeyRemap checks that a single-key remap rule is valid.
func ValidateKeyRemap(r config.KeyRemap) error {
	f, ok := LookupVK(r.FromKey)
	if !ok {
		return fmt.Errorf("无效源按键: %s", r.FromKey)
	}
	t, ok := keyTarget(r.ToKey)
	if !ok {
		return fmt.Errorf("无效目标按键: %s", r.ToKey)
	}
	if f == t {
		return fmt.Errorf("源按键与目标按键不能相同")
	}
	return nil
}

// ValidateShortcutRemap checks that a shortcut remap rule is valid.
func ValidateShortcutRemap(r config.ShortcutRemap) error {
	fm, fv, err := ParseCombo(r.FromCombo)
	if err != nil {
		return fmt.Errorf("源组合键无效: %w", err)
	}
	tm, tv, err := comboTarget(r.ToCombo)
	if err != nil {
		return fmt.Errorf("目标组合键无效: %w", err)
	}
	if fm == tm && fv == tv {
		return fmt.Errorf("源组合键与目标组合键不能相同")
	}
	return nil
}

// Status returns the current engine status.
func (e *Engine) Status() Status {
	e.mu.RLock()
	st := Status{
		Enabled:             e.enabled,
		ActiveKeyRules:      len(e.keyRules),
		ActiveShortcutRules: len(e.shortcutRules),
		LastError:           e.lastErr,
	}
	e.mu.RUnlock()

	e.hookMu.Lock()
	st.HookActive = e.hookRunning
	e.hookMu.Unlock()
	return st
}

// Stop cleanly shuts down the low-level keyboard hook.
func (e *Engine) Stop() {
	e.applyMu.Lock()
	defer e.applyMu.Unlock()
	e.stopHook()
}

func (e *Engine) matchShortcut(mods ModMask, vk uint32, fgExe func() string) (compiledShortcutRule, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if !e.enabled || len(e.shortcutRules) == 0 {
		return compiledShortcutRule{}, false
	}
	var cachedExe string
	exeLoaded := false
	// App-specific rules take priority over global rules
	var globalMatch *compiledShortcutRule
	for i := range e.shortcutRules {
		r := &e.shortcutRules[i]
		if r.fromVK != vk || r.fromMods != mods {
			continue
		}
		if r.targetApp == "" {
			if globalMatch == nil {
				globalMatch = r
			}
			continue
		}
		if !exeLoaded {
			cachedExe = fgExe()
			exeLoaded = true
		}
		if cachedExe == r.targetApp {
			return *r, true
		}
	}
	if globalMatch != nil {
		return *globalMatch, true
	}
	return compiledShortcutRule{}, false
}

func (e *Engine) matchKey(vk uint32, fgExe func() string) (compiledKeyRule, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if !e.enabled || len(e.keyRules) == 0 {
		return compiledKeyRule{}, false
	}
	var cachedExe string
	exeLoaded := false
	var globalMatch *compiledKeyRule
	for i := range e.keyRules {
		r := &e.keyRules[i]
		if r.fromVK != vk {
			continue
		}
		if r.targetApp == "" {
			if globalMatch == nil {
				globalMatch = r
			}
			continue
		}
		if !exeLoaded {
			cachedExe = fgExe()
			exeLoaded = true
		}
		if cachedExe == r.targetApp {
			return *r, true
		}
	}
	if globalMatch != nil {
		return *globalMatch, true
	}
	return compiledKeyRule{}, false
}
