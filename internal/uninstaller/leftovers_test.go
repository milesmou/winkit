//go:build windows

package uninstaller

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSafePathProtection(t *testing.T) {
	forbidden := []string{
		`C:\`,
		`C:\Windows`,
		`C:\Windows\System32`,
		`C:\Windows\System32\drivers`,
		os.Getenv("ProgramFiles"),
		os.Getenv("ProgramFiles(x86)"),
		os.Getenv("APPDATA"),
		os.Getenv("LOCALAPPDATA"),
		filepath.Join(os.Getenv("APPDATA"), "Microsoft"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Google"),
	}
	for _, p := range forbidden {
		if p == "" {
			continue
		}
		if isSafePathToDelete(p) {
			t.Errorf("isSafePathToDelete(%q) = true, MUST be false", p)
		}
	}

	safe := filepath.Join(os.Getenv("LOCALAPPDATA"), "MyCustomTestApp_12345")
	if !isSafePathToDelete(safe) {
		t.Errorf("isSafePathToDelete(%q) = false, expected true", safe)
	}
}

func TestNormalizeAndMatch(t *testing.T) {
	if got := normalizeAppName("7-Zip 24.08 (x64)"); got != "7-Zip" {
		t.Errorf("normalizeAppName = %q, want %q", got, "7-Zip")
	}
	if !isTightMatch("7-Zip", "7-Zip") || !isTightMatch("7zip", "7-Zip") {
		t.Error("expected tight match for 7-Zip")
	}
	if isSearchableToken("Microsoft") || isSearchableToken("App") {
		t.Error("expected generic/short token to be rejected")
	}
	exe, args := splitCommandLine(`"C:\Program Files\Demo App\unins000.exe" /SILENT`)
	if exe != `C:\Program Files\Demo App\unins000.exe` || args != `/SILENT` {
		t.Errorf("splitCommandLine = (%q, %q)", exe, args)
	}
}
