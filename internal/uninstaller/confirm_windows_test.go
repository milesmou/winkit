package uninstaller

import "testing"

func TestConfirmRemoval(t *testing.T) {
	// Read-only probes. Never invoke a real uninstaller or mutate the registry.
	for _, tc := range []struct {
		path    string
		removed bool
	}{
		{"", false},
		{`HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion`, false},
		{`HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\WinKit-Test-NotInstalled-38BD1662`, true},
	} {
		err := confirmRemoval(AppEntry{RegistryPath: tc.path})
		if (err == nil) != tc.removed {
			t.Errorf("%s: %v", tc.path, err)
		}
	}
}
