package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"winkit/internal/community"
	"winkit/internal/config"
)

func TestStartupShortcut(t *testing.T) {
	store := config.NewStore(t.TempDir())
	if got := store.Get().PaletteShortcut; got != "Alt+Space" {
		t.Fatalf("default shortcut = %q", got)
	}
	for _, tc := range []struct {
		preferred string
		available string
		want      []string
	}{
		{store.Get().PaletteShortcut, "Alt+Shift+Space", []string{"Alt+Space", "Alt+Shift+Space"}},
		{store.Get().PaletteShortcut, "Alt+Space", []string{"Alt+Space"}},
		{"Alt+Q", "Alt+Q", []string{"Alt+Q"}},
		{"Alt+Q", "Alt+Space", []string{"Alt+Q", "Alt+Space"}},
		{"", "", []string{"Alt+Space", "Alt+Shift+Space", "Ctrl+Alt+Space"}},
	} {
		var tried []string
		registerStartupShortcut(tc.preferred, func(sc string) error {
			tried = append(tried, sc)
			if sc == tc.available {
				return nil
			}
			return errors.New("occupied")
		})
		if !slices.Equal(tried, tc.want) {
			t.Errorf("preferred %q, available %q: tried %v, want %v", tc.preferred, tc.available, tried, tc.want)
		}
	}
}

type testHotkeys map[string]func()

func (k testHotkeys) Register(sc string, fn func()) error {
	if _, ok := k[sc]; ok {
		return errors.New("busy")
	}
	k[sc] = fn
	return nil
}
func (k testHotkeys) Unregister(sc string) { delete(k, sc) }

func TestCaptureShortcut(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"theme":"dark","keymapEnabled":false,"paletteShortcut":"Alt+Q"}`), 0600); err != nil {
		t.Fatal(err)
	}
	a := winKitApp{store: config.NewStore(dir)}
	const def = "Ctrl+Alt+A"
	if a.store.Get().CaptureShortcut != def {
		t.Fatal("legacy settings did not get the default")
	}
	keys := testHotkeys{def: nil, "Alt+Q": nil}
	if a.bindCaptureShortcut(def, keys) == nil || a.activeCapture != "" {
		t.Fatal("claimed an occupied shortcut")
	}
	delete(keys, def)
	if err := a.bindCaptureShortcut(def, keys); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"Alt+Q", "Ctrl+Alt", "A", ""} {
		if a.bindCaptureShortcut(bad, keys) == nil || keys[def] == nil || a.store.Get().CaptureShortcut != def {
			t.Fatalf("bad update %q replaced the shortcut", bad)
		}
	}
	const next = "Ctrl+Shift+S"
	if err := a.bindCaptureShortcut(next, keys); err != nil {
		t.Fatal(err)
	}
	if err := a.bindCaptureShortcut(next, keys); err != nil {
		t.Fatal("same shortcut should be a no-op", err)
	}
	cfg := config.NewStore(dir).Get()
	if cfg.CaptureShortcut != next || keys[def] != nil || keys[next] == nil || cfg.PaletteShortcut != "Alt+Q" || cfg.Theme != "dark" || cfg.KeymapEnabled {
		t.Fatalf("settings after restart: %+v", cfg)
	}
	if err := os.Mkdir(path+".tmp", 0700); err != nil {
		t.Fatal(err)
	}
	if a.bindCaptureShortcut(def, keys) == nil || keys[def] != nil || keys[next] == nil || a.activeCapture != next || a.store.Get().CaptureShortcut != next {
		t.Fatal("failed save should leave previous binding and preferences intact")
	}
}

func TestSilentLogin(t *testing.T) {
	for _, tc := range []struct {
		login, silent, relaunched, tray, want bool
	}{
		{true, true, false, true, true},
		{false, true, false, true, false},
		{true, false, false, true, false},
		{true, true, true, true, false},
		{true, true, false, false, false},
	} {
		if got := silentLaunch(tc.login, tc.silent, tc.relaunched, tc.tray); got != tc.want {
			t.Errorf("silentLaunch for %+v = %v", tc, got)
		}
	}
}

func TestSilentLoginPreference(t *testing.T) {
	dir := t.TempDir()
	if !config.NewStore(dir).Get().SilentAtLogin {
		t.Fatal("new installations should start silently at login")
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"theme":"dark"}`), 0600); err != nil {
		t.Fatal(err)
	}
	store := config.NewStore(dir)
	if cfg := store.Get(); !cfg.SilentAtLogin || cfg.Theme != "dark" {
		t.Fatalf("legacy settings lost defaults or saved theme: %+v", cfg)
	}
	if _, err := store.Update(func(cfg *config.Settings) { cfg.SilentAtLogin = false }); err != nil {
		t.Fatal(err)
	}
	if config.NewStore(dir).Get().SilentAtLogin {
		t.Fatal("explicit opt-out was lost on reload")
	}
}

func TestUnlockTarget(t *testing.T) {
	const file = `C:\示例 目录\测试 & #100%.txt`
	if got := unlockTarget([]string{"--unlock", file}); got != file {
		t.Fatal(got)
	}
	for _, args := range [][]string{
		{}, {"--unlock"}, {"--unlock", "file.txt"}, {"--unlock", file, "extra"}, {"--other", file},
		{"--unlock", `\\server\share\file`}, {"--unlock", `C:\file:stream`}, {"--unlock", "C:\\a\x00"},
	} {
		if got := unlockTarget(args); got != "" {
			t.Fatal("invalid unlock route", args)
		}
	}
}

func TestPopupRulesPersist(t *testing.T) {
	dir := t.TempDir()
	store := config.NewStore(dir)
	rule := config.PopupRule{Path: `C:\广告测试\demo.exe`, Title: "今日推荐", Class: "test-promo", Width: 350, Height: 220}
	if _, err := store.Update(func(s *config.Settings) { addPopup(s, rule) }); err != nil {
		t.Fatal(err)
	}
	state := store.Get()
	if !state.PopupEnabled || len(state.PopupRules) != 1 || !state.PopupRules[0].Enabled {
		t.Fatal("missing enabled rule")
	}
	id := state.PopupRules[0].ID
	state.PopupRules[0].Title = "changed"
	if store.Get().PopupRules[0].Title != rule.Title {
		t.Fatal("store aliases mutable rules")
	}
	if _, err := store.Update(func(s *config.Settings) { s.PopupRules[0].Enabled = false; addPopup(s, rule); s.PopupEnabled = false }); err != nil {
		t.Fatal(err)
	}
	loaded := config.NewStore(dir).Get()
	if loaded.PopupEnabled || len(loaded.PopupRules) != 1 || !loaded.PopupRules[0].Enabled || loaded.PopupRules[0].ID != id {
		t.Fatal("unexpected popup settings", loaded)
	}
}

func TestPopupCommunitySchedule(t *testing.T) {
	var p popupSubscription
	defer p.stop()
	cfg := config.Settings{PopupEnabled: true}
	p.sync(cfg)
	if p.timer != nil || p.cancel != nil || p.snapshot.Rules != nil {
		t.Fatal("community should be opt-in")
	}
	p.snapshot = community.Load(t.TempDir())
	p.snapshot.Checked = time.Now()
	cfg.PopupCommunity = true
	p.sync(cfg)
	timer := p.timer
	if timer == nil || p.cancel != nil {
		t.Fatal("should wait for next daily check")
	}
	p.sync(cfg)
	if timer != p.timer {
		t.Fatal("manual change reset daily check")
	}
	cfg.PopupEnabled = false
	p.sync(cfg)
	if p.timer != nil {
		t.Fatal("scheduled check survived pause")
	}
	ctx, cancel := context.WithCancel(t.Context())
	p.cancel = cancel
	cfg.PopupEnabled = true
	cfg.PopupCommunity = false
	p.sync(cfg)
	if ctx.Err() == nil || p.cancel != nil {
		t.Fatal("download survived opt-out")
	}
}
