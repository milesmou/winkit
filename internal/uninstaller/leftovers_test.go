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

func TestBoundSelections(t *testing.T) {
	item := LeftoverItem{ID: "scan1:reg:1", Path: `HKLM\SOFTWARE\SampleTool`, RegistryView: "64", Kind: LeftoverRegistry, Selected: true}
	scan := ScanResult{Items: []LeftoverItem{item}, AppName: "SampleTool"}
	for _, ids := range [][]string{nil, {"scan2:reg:1"}, {item.ID, item.ID}, {item.Path}} {
		if _, err := Selection(scan, ids, false); err == nil {
			t.Fatal(ids)
		}
	}
	req, err := Selection(scan, []string{item.ID}, false)
	if err != nil || !ValidMachineCleanup(req) {
		t.Fatal("valid selection", err)
	}
	for _, path := range []string{`HKLM\SOFTWARE`, `HKLM\SOFTWARE\Microsoft\SampleTool`, `HKLM\SOFTWARE\NotTheApp`, `HKLM\SYSTEM\SampleTool`, `HKCU\SOFTWARE\SampleTool`, `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`} {
		req.Items[0].Path = path
		if ValidMachineCleanup(req) {
			t.Error(path)
		}
	}
	req.Items[0].Kind = LeftoverDir
	for _, path := range []string{`C:\Windows\SampleTool`, `C:\Program Files\..\SampleTool`, `D:\Folder\AnotherTool`, `\\server\share\SampleTool`} {
		req.Items[0].Path = path
		if ValidMachineCleanup(req) {
			t.Error(path)
		}
	}
}

func TestLocalCleanupSkipsElevation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "WinKitSampleItem")
	if err := os.WriteFile(path, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	req := CleanRequest{AppName: "Sample", Items: []LeftoverItem{{Path: path, Kind: LeftoverFile, Selected: true}}}
	result, err := CleanLeftovers(req, t.TempDir(), func(CleanRequest) (CleanResult, error) { t.Fatal("unexpected prompt"); return CleanResult{}, nil })
	if err != nil || result.RemovedCount != 1 || len(result.Errors) != 0 {
		t.Fatal(result, err)
	}
}
