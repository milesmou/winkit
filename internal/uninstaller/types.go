package uninstaller

// AppKind distinguishes Win32 desktop programs from Microsoft Store (UWP/AppX) packages.
type AppKind string

const (
	KindWin32 AppKind = "win32"
	KindUWP   AppKind = "uwp"
)

// AppEntry represents one installed Windows application.
type AppEntry struct {
	ID                   string  `json:"id"`
	Kind                 AppKind `json:"kind"`
	Name                 string  `json:"name"`
	Version              string  `json:"version"`
	Publisher            string  `json:"publisher"`
	InstallDate          string  `json:"installDate"`          // YYYY-MM-DD
	InstallLocation      string  `json:"installLocation"`      // folder path if known
	SizeBytes            int64   `json:"sizeBytes"`            // estimated bytes
	UninstallString      string  `json:"uninstallString"`
	QuietUninstallString string  `json:"quietUninstallString"`
	DisplayIcon          string  `json:"displayIcon"`
	RegistryPath         string  `json:"registryPath"`         // e.g. HKLM\SOFTWARE\...\Uninstall\Foo
	RegistryView         string  `json:"registryView"`         // "64" | "32" | ""
	PackageFullName      string  `json:"packageFullName"`      // UWP only
	IsSystemComponent    bool    `json:"isSystemComponent"`
	IsWindowsInstaller   bool    `json:"isWindowsInstaller"`
	URLInfoAbout         string  `json:"urlInfoAbout"`
}

// LeftoverKind identifies whether a residual artifact is a file, directory, or registry key.
type LeftoverKind string

const (
	LeftoverDir      LeftoverKind = "dir"
	LeftoverFile     LeftoverKind = "file"
	LeftoverRegistry LeftoverKind = "registry"
)

// LeftoverItem is a single residual file, folder, or registry key detected for an app.
type LeftoverItem struct {
	ID           string       `json:"id"`
	Kind         LeftoverKind `json:"kind"`
	Path         string       `json:"path"`
	RegistryView string       `json:"registryView,omitempty"` // "64" | "32"
	SizeBytes    int64        `json:"sizeBytes"`
	FileCount    int          `json:"fileCount"`
	Reason       string       `json:"reason"`
	Selected     bool         `json:"selected"`
}

// ScanResult holds all residual artifacts detected for a target application.
type ScanResult struct {
	AppID       string         `json:"appId"`
	AppName     string         `json:"appName"`
	Items       []LeftoverItem `json:"items"`
	TotalBytes  int64          `json:"totalBytes"`
	ScannedDirs int            `json:"scannedDirs"`
}

// CleanRequest specifies which leftover items to clean and safety options.
type CleanRequest struct {
	AppName       string         `json:"appName"`
	Items         []LeftoverItem `json:"items"`
	UseRecycleBin bool           `json:"useRecycleBin"`
}

// CleanError records a single failed cleanup item.
type CleanError struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

// CleanResult summarizes what was cleaned and where registry backups were saved.
type CleanResult struct {
	RemovedCount int          `json:"removedCount"`
	FreedBytes   int64        `json:"freedBytes"`
	BackupDir    string       `json:"backupDir,omitempty"`
	Errors       []CleanError `json:"errors"`
}
