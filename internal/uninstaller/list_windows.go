//go:build windows

package uninstaller

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"
)

type regSource struct {
	root       registry.Key
	rootLabel  string
	subpath    string
	accessView uint32
	viewLabel  string
}

var uninstallSources = []regSource{
	{registry.LOCAL_MACHINE, "HKLM", `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, registry.WOW64_64KEY, "64"},
	{registry.LOCAL_MACHINE, "HKLM", `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`, registry.WOW64_32KEY, "32"},
	{registry.CURRENT_USER, "HKCU", `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, registry.WOW64_64KEY, "64"},
	{registry.CURRENT_USER, "HKCU", `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`, registry.WOW64_32KEY, "32"},
}

// ListWin32Apps reads installed desktop applications from Windows Uninstall registry hives.
func ListWin32Apps(includeSystem bool) ([]AppEntry, error) {
	seen := make(map[string]bool)
	var apps []AppEntry

	for _, src := range uninstallSources {
		k, err := registry.OpenKey(src.root, src.subpath, registry.ENUMERATE_SUB_KEYS|src.accessView)
		if err != nil {
			continue
		}
		names, err := k.ReadSubKeyNames(-1)
		_ = k.Close()
		if err != nil {
			continue
		}

		for _, sub := range names {
			fullSub := src.subpath + `\` + sub
			sk, err := registry.OpenKey(src.root, fullSub, registry.QUERY_VALUE|src.accessView)
			if err != nil {
				continue
			}

			displayName := readRegString(sk, "DisplayName")
			if strings.TrimSpace(displayName) == "" {
				_ = sk.Close()
				continue
			}

			sysComp, _, _ := sk.GetIntegerValue("SystemComponent")
			parentKey := readRegString(sk, "ParentKeyName")
			releaseType := readRegString(sk, "ReleaseType")
			uninstallStr := readRegString(sk, "UninstallString")
			quietStr := readRegString(sk, "QuietUninstallString")

			isSys := sysComp == 1 || parentKey != "" ||
				strings.EqualFold(releaseType, "Update") ||
				strings.EqualFold(releaseType, "Security Update") ||
				strings.EqualFold(releaseType, "Hotfix") ||
				(uninstallStr == "" && quietStr == "")

			if isSys && !includeSystem {
				_ = sk.Close()
				continue
			}

			version := readRegString(sk, "DisplayVersion")
			publisher := readRegString(sk, "Publisher")
			installLoc := cleanInstallLocation(readRegString(sk, "InstallLocation"))
			installDate := formatInstallDate(readRegString(sk, "InstallDate"))
			displayIcon := cleanIconPath(readRegString(sk, "DisplayIcon"))
			urlInfo := readRegString(sk, "URLInfoAbout")
			estKB, _, _ := sk.GetIntegerValue("EstimatedSize")
			winInst, _, _ := sk.GetIntegerValue("WindowsInstaller")
			_ = sk.Close()

			// Deduplicate identical entries mirrored across views
			dedupKey := strings.ToLower(strings.TrimSpace(displayName)) + "|" + strings.ToLower(strings.TrimSpace(uninstallStr))
			if seen[dedupKey] {
				continue
			}
			seen[dedupKey] = true

			regPath := fmt.Sprintf(`%s\%s`, src.rootLabel, fullSub)

			// Infer install location from DisplayIcon if InstallLocation is empty
			if installLoc == "" && displayIcon != "" {
				if dir := filepath.Dir(displayIcon); isLikelyAppDir(dir) {
					installLoc = dir
				}
			}

			apps = append(apps, AppEntry{
				ID:                   fmt.Sprintf("win32:%s:%s", src.viewLabel, regPath),
				Kind:                 KindWin32,
				Name:                 strings.TrimSpace(displayName),
				Version:              strings.TrimSpace(version),
				Publisher:            strings.TrimSpace(publisher),
				InstallDate:          installDate,
				InstallLocation:      installLoc,
				SizeBytes:            int64(estKB) * 1024,
				UninstallString:      strings.TrimSpace(uninstallStr),
				QuietUninstallString: strings.TrimSpace(quietStr),
				DisplayIcon:          displayIcon,
				RegistryPath:         regPath,
				RegistryView:         src.viewLabel,
				IsSystemComponent:    isSys,
				IsWindowsInstaller:   winInst == 1,
				URLInfoAbout:         strings.TrimSpace(urlInfo),
			})
		}
	}

	slices.SortFunc(apps, func(a, b AppEntry) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return apps, nil
}

type appxJSON struct {
	Name            string `json:"Name"`
	PackageFullName string `json:"PackageFullName"`
	Publisher       string `json:"Publisher"`
	Version         string `json:"Version"`
	InstallLocation string `json:"InstallLocation"`
}

// ListUWPApps enumerates non-framework Microsoft Store (AppX/MSIX) applications.
func ListUWPApps(includeSystem bool) ([]AppEntry, error) {
	filter := `-not $_.IsFramework -and -not $_.NonRemovable -and $_.SignatureKind -ne 'System'`
	if includeSystem {
		filter = `-not $_.IsFramework`
	}
	script := fmt.Sprintf(
		`$pkgs = @(Get-AppxPackage | Where-Object { %s } | Select-Object Name, PackageFullName, Publisher, Version, InstallLocation); ConvertTo-Json -InputObject $pkgs -Compress`,
		filter,
	)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := runAppxCommand(ctx, script)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("查询商店应用超时，请稍后刷新")
		}
		return nil, fmt.Errorf("查询商店应用失败：%w", err)
	}
	return parseAppxList(out)
}

func parseAppxList(out []byte) ([]AppEntry, error) {
	raw := strings.TrimSpace(strings.TrimPrefix(string(out), "\ufeff"))
	if raw == "" || raw == "null" {
		return nil, fmt.Errorf("Windows 未返回商店应用列表，请刷新重试")
	}
	if strings.HasPrefix(raw, "{") {
		raw = "[" + raw + "]"
	}
	var pkgs []appxJSON
	if err := json.Unmarshal([]byte(raw), &pkgs); err != nil {
		return nil, fmt.Errorf("无法解析商店应用列表：%w", err)
	}

	apps := make([]AppEntry, 0, len(pkgs))
	for _, p := range pkgs {
		if p.Name == "" || p.PackageFullName == "" {
			continue
		}
		display := friendlyUWPName(p.Name)
		pub := friendlyUWPPublisher(p.Publisher)
		apps = append(apps, AppEntry{
			ID:              "uwp:" + p.PackageFullName,
			Kind:            KindUWP,
			Name:            display,
			Version:         p.Version,
			Publisher:       pub,
			InstallLocation: p.InstallLocation,
			PackageFullName: p.PackageFullName,
		})
	}

	slices.SortFunc(apps, func(a, b AppEntry) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return apps, nil
}

func readRegString(k registry.Key, name string) string {
	val, _, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	return val
}

func formatInstallDate(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) == 8 {
		for i := 0; i < 8; i++ {
			if s[i] < '0' || s[i] > '9' {
				return s
			}
		}
		return s[0:4] + "-" + s[4:6] + "-" + s[6:8]
	}
	return s
}

func cleanInstallLocation(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, `"`)
	s = strings.TrimRight(s, `\/`)
	if s == "" {
		return ""
	}
	if _, err := os.Stat(s); err != nil {
		return s
	}
	return filepath.Clean(s)
}

func cleanIconPath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Strip ",0" or ",-101" icon index suffix
	if idx := strings.LastIndex(s, ","); idx > 0 {
		s = s[:idx]
	}
	s = strings.TrimSpace(strings.Trim(s, `"`))
	if _, err := os.Stat(s); err == nil {
		return s
	}
	return ""
}

func isLikelyAppDir(dir string) bool {
	if dir == "" || dir == "." {
		return false
	}
	low := strings.ToLower(filepath.Clean(dir))
	if strings.Contains(low, `\windows\`) || strings.HasSuffix(low, `\system32`) || strings.HasSuffix(low, `\syswow64`) {
		return false
	}
	if strings.HasSuffix(low, `\program files`) || strings.HasSuffix(low, `\program files (x86)`) {
		return false
	}
	return true
}

func friendlyUWPName(pkgName string) string {
	// Turn "Microsoft.WindowsCalculator" -> "WindowsCalculator" / clean dots
	parts := strings.Split(pkgName, ".")
	if len(parts) >= 2 {
		last := parts[len(parts)-1]
		if len(last) >= 3 && !strings.EqualFold(last, "app") {
			return last
		}
	}
	return pkgName
}

func friendlyUWPPublisher(distinguished string) string {
	for _, seg := range strings.Split(distinguished, ",") {
		seg = strings.TrimSpace(seg)
		if strings.HasPrefix(seg, "O=") {
			return strings.TrimPrefix(seg, "O=")
		}
		if strings.HasPrefix(seg, "CN=") {
			return strings.TrimPrefix(seg, "CN=")
		}
	}
	return distinguished
}
