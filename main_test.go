package main

import (
	"errors"
	"slices"
	"testing"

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
