package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

func TestNotepadLaunchTarget(t *testing.T) {
	root, _ := windows.GetWindowsDirectory()
	for id, want := range map[string]bool{
		"Microsoft.WindowsNotepad_8wekyb3d8bbwe!App":   true,
		"Microsoft.Windows.Notepad":                    true,
		filepath.Join(root, "System32", "notepad.exe"): true,
		`D:\Fake\notepad.exe`:                          false,
		"Rizonesoft.Notepad3":                          false,
		"Microsoft.WindowsNotepad_fake!App":            false,
		"Notepad++":                                    false,
	} {
		if isWindowsNotepad(mygo.InstalledApp{ID: id, Name: "记事本"}) != want {
			t.Error(id)
		}
	}
}
