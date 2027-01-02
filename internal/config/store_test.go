package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestBackupRecovery(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	for _, theme := range []string{"dark", "light"} {
		_, err := store.Update(func(c *Settings) { c.Theme = theme; c.PinnedApps = []string{"editor"} })
		if err != nil {
			t.Fatal(err)
		}
	}
	path := store.filePath
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	restored := NewStore(dir)
	cfg := restored.Get()
	if cfg.Theme != "dark" || !slices.Equal(cfg.PinnedApps, []string{"editor"}) || restored.Notice() == "" {
		t.Fatal(cfg)
	}
	damaged, _ := filepath.Glob(path + ".corrupt-*")
	if len(damaged) != 1 {
		t.Fatal(damaged)
	}
	if raw, _ := os.ReadFile(damaged[0]); string(raw) != "{" {
		t.Fatal("corrupt original lost")
	}
	if NewStore(dir).Get().Theme != "dark" {
		t.Fatal("not restored to disk")
	}
}
func TestUnreadableAndExternallyChangedConfig(t *testing.T) {
	for _, raw := range []string{"", "{", "null", "bad"} {
		dir := t.TempDir()
		path := filepath.Join(dir, "settings.json")
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		store := NewStore(dir)
		if _, err := store.Update(func(c *Settings) { c.RecentApps = []string{"new"} }); err == nil || store.Notice() == "" {
			t.Fatal(raw)
		}
		if data, _ := os.ReadFile(path); string(data) != raw {
			t.Fatal("overwrote broken file")
		}
	}
	s := NewStore(t.TempDir())
	if err := os.WriteFile(s.filePath, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(func(c *Settings) { c.Theme = "dark" }); err == nil {
		t.Fatal("overwrote external edit")
	}
}
func TestRuntimeRollback(t *testing.T) {
	for _, failApply := range []bool{true, false} {
		s := NewStore(t.TempDir())
		if _, err := s.Update(func(c *Settings) { c.Theme = "light" }); err != nil {
			t.Fatal(err)
		}
		if !failApply {
			if err := os.WriteFile(s.filePath, []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		var attempts []bool
		_, err := s.UpdateApplied(func(c *Settings) { c.KeymapEnabled = true }, func(c Settings) error {
			attempts = append(attempts, c.KeymapEnabled)
			if c.KeymapEnabled && failApply {
				return errors.New("hook unavailable")
			}
			return nil
		})
		if err == nil || s.Get().KeymapEnabled || NewStore(s.Dir()).Get().KeymapEnabled || !slices.Equal(attempts, []bool{true, false}) {
			t.Fatal(err, attempts)
		}
	}
}
