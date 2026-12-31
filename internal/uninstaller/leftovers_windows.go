//go:build windows

package uninstaller

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows/registry"
)

// protectedNames are generic vendor, system, or shared runtime names that MUST NEVER be matched as leftovers.
var protectedNames = map[string]bool{
	"windows": true, "microsoft": true, "system": true, "system32": true, "syswow64": true,
	"program files": true, "program files (x86)": true, "programdata": true, "common files": true,
	"appdata": true, "local": true, "locallow": true, "roaming": true, "temp": true, "tmp": true,
	"users": true, "public": true, "default": true, "desktop": true, "documents": true, "downloads": true,
	"windowsapps": true, "start menu": true, "programs": true, "startup": true, "packages": true,
	"drivers": true, "intel": true, "amd": true, "nvidia": true, "realtek": true,
	"dotnet": true, "runtime": true, "redistributable": true, "visual c++": true, "vc++": true,
	"google": true, "apple": true, "adobe": true, "mozilla": true, "oracle": true, "java": true,
	"python": true, "nodejs": true, "git": true, "winkit": true, "software": true, "classes": true,
	"policies": true, "uninstall": true, "currentversion": true, "run": true, "runonce": true,
}

var (
	versionSuffixRe = regexp.MustCompile(`(?i)\s*(?:v?\d+(?:\.\d+)+|\(x64\)|\(x86\)|\(64-bit\)|\(32-bit\)|64-bit|32-bit|x64|x86|setup|installer)\s*$`)
	nonAlnumRe      = regexp.MustCompile(`[^a-z0-9\p{Han}]+`)
)

// ScanLeftovers searches for residual files, folders, and registry keys belonging to app.
func ScanLeftovers(app AppEntry) ScanResult {
	res := ScanResult{
		AppID:   app.ID,
		AppName: app.Name,
		Items:   []LeftoverItem{},
	}

	appToken := normalizeAppName(app.Name)
	pubToken := normalizeAppName(app.Publisher)
	seenPaths := map[string]bool{}
	idx := 0
	nextID := func(prefix string) string {
		idx++
		return fmt.Sprintf("%s:%d", prefix, idx)
	}

	addFS := func(path string, reason string) {
		clean := filepath.Clean(path)
		low := strings.ToLower(clean)
		if seenPaths[low] || !isSafePathToDelete(clean) {
			return
		}
		info, err := os.Stat(clean)
		if err != nil {
			return
		}
		seenPaths[low] = true
		item := LeftoverItem{
			ID:       nextID("fs"),
			Path:     clean,
			Reason:   reason,
			Selected: true,
		}
		if info.IsDir() {
			item.Kind = LeftoverDir
			item.SizeBytes, item.FileCount = measureDir(clean, 4000)
		} else {
			item.Kind = LeftoverFile
			item.SizeBytes = info.Size()
			item.FileCount = 1
		}
		res.Items = append(res.Items, item)
		res.TotalBytes += item.SizeBytes
	}

	addReg := func(fullPath, view, reason string) {
		low := strings.ToLower(fullPath) + "|" + view
		if seenPaths[low] || !regKeyExists(fullPath, view) {
			return
		}
		seenPaths[low] = true
		res.Items = append(res.Items, LeftoverItem{
			ID:           nextID("reg"),
			Kind:         LeftoverRegistry,
			Path:         fullPath,
			RegistryView: view,
			Reason:       reason,
			Selected:     true,
		})
	}

	// 1. Check recorded InstallLocation (if still present and safe)
	if app.InstallLocation != "" {
		addFS(app.InstallLocation, "原安装目录残留")
	}

	// 2. Scan standard Windows application data & install roots for tight name matches
	if isSearchableToken(appToken) {
		scanRoots := []struct {
			dir    string
			reason string
		}{
			{os.Getenv("ProgramFiles"), "Program Files 残留目录"},
			{os.Getenv("ProgramFiles(x86)"), "Program Files (x86) 残留目录"},
			{os.Getenv("LOCALAPPDATA"), "AppData\\Local 残留数据"},
			{os.Getenv("APPDATA"), "AppData\\Roaming 配置残留"},
			{os.Getenv("ProgramData"), "ProgramData 共享数据残留"},
		}
		for _, root := range scanRoots {
			if root.dir == "" {
				continue
			}
			res.ScannedDirs++
			entries, err := os.ReadDir(root.dir)
			if err != nil {
				continue
			}
			for _, ent := range entries {
				name := ent.Name()
				entPath := filepath.Join(root.dir, name)
				if ent.IsDir() && isTightMatch(name, appToken) {
					addFS(entPath, root.reason)
					continue
				}
				// Also check <Publisher>\<AppName> (e.g. AppData\Roaming\Vendor\App)
				if ent.IsDir() && pubToken != "" && isTightMatch(name, pubToken) {
					subEntries, err := os.ReadDir(entPath)
					if err != nil {
						continue
					}
					for _, sub := range subEntries {
						if isTightMatch(sub.Name(), appToken) {
							addFS(filepath.Join(entPath, sub.Name()), root.reason+"（厂商子目录）")
						}
					}
				}
			}
		}

		// 3. Scan Start Menu shortcuts
		startMenus := []string{
			filepath.Join(os.Getenv("ProgramData"), `Microsoft\Windows\Start Menu\Programs`),
			filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`),
		}
		for _, sm := range startMenus {
			if sm == "" {
				continue
			}
			res.ScannedDirs++
			entries, err := os.ReadDir(sm)
			if err != nil {
				continue
			}
			for _, ent := range entries {
				base := strings.TrimSuffix(ent.Name(), filepath.Ext(ent.Name()))
				if isTightMatch(base, appToken) {
					addFS(filepath.Join(sm, ent.Name()), "开始菜单快捷方式残留")
				}
			}
		}

		// 4. Scan HKCU / HKLM Software registry keys
		type regRootScan struct {
			root      registry.Key
			rootLabel string
			subpath   string
			viewFlag  uint32
			viewLabel string
		}
		regScans := []regRootScan{
			{registry.CURRENT_USER, "HKCU", `SOFTWARE`, registry.WOW64_64KEY, "64"},
			{registry.LOCAL_MACHINE, "HKLM", `SOFTWARE`, registry.WOW64_64KEY, "64"},
			{registry.LOCAL_MACHINE, "HKLM", `SOFTWARE\WOW6432Node`, registry.WOW64_32KEY, "32"},
		}
		for _, rs := range regScans {
			k, err := registry.OpenKey(rs.root, rs.subpath, registry.ENUMERATE_SUB_KEYS|rs.viewFlag)
			if err != nil {
				continue
			}
			names, err := k.ReadSubKeyNames(-1)
			_ = k.Close()
			if err != nil {
				continue
			}
			for _, sub := range names {
				if isTightMatch(sub, appToken) {
					addReg(fmt.Sprintf(`%s\%s\%s`, rs.rootLabel, rs.subpath, sub), rs.viewLabel, "注册表软件配置残留")
					continue
				}
				if pubToken != "" && isTightMatch(sub, pubToken) {
					pk, err := registry.OpenKey(rs.root, rs.subpath+`\`+sub, registry.ENUMERATE_SUB_KEYS|rs.viewFlag)
					if err != nil {
						continue
					}
					subNames, err := pk.ReadSubKeyNames(-1)
					_ = pk.Close()
					if err != nil {
						continue
					}
					for _, child := range subNames {
						if isTightMatch(child, appToken) {
							addReg(fmt.Sprintf(`%s\%s\%s\%s`, rs.rootLabel, rs.subpath, sub, child), rs.viewLabel, "注册表厂商子项残留")
						}
					}
				}
			}
		}
	}

	// 5. Check if the Uninstall registry entry itself still exists
	if app.RegistryPath != "" {
		addReg(app.RegistryPath, app.RegistryView, "已卸载/损坏的卸载注册表项")
	}

	return res
}

// CleanLeftovers safely deletes selected residual items.
// Registry keys are exported to .reg backups before deletion; files default to Recycle Bin.
func CleanLeftovers(req CleanRequest, backupBaseDir string) CleanResult {
	result := CleanResult{
		Errors: []CleanError{},
	}

	var regItems []LeftoverItem
	var fsItems []LeftoverItem
	for _, it := range req.Items {
		if !it.Selected {
			continue
		}
		if it.Kind == LeftoverRegistry {
			regItems = append(regItems, it)
		} else {
			fsItems = append(fsItems, it)
		}
	}

	// Export registry backups first
	if len(regItems) > 0 && backupBaseDir != "" {
		safeName := nonAlnumRe.ReplaceAllString(strings.ToLower(req.AppName), "_")
		safeName = strings.Trim(safeName, "_")
		if safeName == "" {
			safeName = "app"
		}
		bDir := filepath.Join(backupBaseDir, fmt.Sprintf("%s_%s", safeName, time.Now().Format("20060102_150405")))
		if err := os.MkdirAll(bDir, 0o755); err == nil {
			result.BackupDir = bDir
			for i, it := range regItems {
				outFile := filepath.Join(bDir, fmt.Sprintf("backup_%02d.reg", i+1))
				_ = exportRegistryKey(it.Path, outFile)
			}
		}
	}

	// Remove registry keys
	for _, it := range regItems {
		if err := deleteRegistryTree(it.Path, it.RegistryView); err != nil {
			result.Errors = append(result.Errors, CleanError{Path: it.Path, Error: err.Error()})
			continue
		}
		result.RemovedCount++
	}

	// Remove files & folders
	for _, it := range fsItems {
		if !isSafePathToDelete(it.Path) {
			result.Errors = append(result.Errors, CleanError{Path: it.Path, Error: "受保护的系统路径，已拒绝删除"})
			continue
		}
		var err error
		if req.UseRecycleBin {
			err = mygo.Shell.TrashItem(it.Path)
		} else {
			err = os.RemoveAll(it.Path)
		}
		if err != nil {
			result.Errors = append(result.Errors, CleanError{Path: it.Path, Error: err.Error()})
			continue
		}
		result.RemovedCount++
		result.FreedBytes += it.SizeBytes
	}

	return result
}

// ForceRemoveRegistryEntry backs up and removes a broken Uninstall registry key.
func ForceRemoveRegistryEntry(app AppEntry, backupBaseDir string) (string, error) {
	if app.RegistryPath == "" {
		return "", fmt.Errorf("该应用没有关联的 Win32 注册表项")
	}
	res := CleanLeftovers(CleanRequest{
		AppName: app.Name,
		Items: []LeftoverItem{{
			ID:           "force:reg",
			Kind:         LeftoverRegistry,
			Path:         app.RegistryPath,
			RegistryView: app.RegistryView,
			Selected:     true,
		}},
	}, backupBaseDir)
	if len(res.Errors) > 0 {
		return res.BackupDir, fmt.Errorf("%s", res.Errors[0].Error)
	}
	return res.BackupDir, nil
}

func normalizeAppName(name string) string {
	s := strings.TrimSpace(name)
	for {
		next := strings.TrimSpace(versionSuffixRe.ReplaceAllString(s, ""))
		if next == s || next == "" {
			break
		}
		s = next
	}
	return strings.TrimSpace(s)
}

func isSearchableToken(token string) bool {
	low := strings.ToLower(strings.TrimSpace(token))
	if low == "" || protectedNames[low] {
		return false
	}
	compact := nonAlnumRe.ReplaceAllString(low, "")
	// Require at least 4 characters (or 2+ CJK characters) to avoid false positives like "Go", "App", "Pro"
	runes := []rune(compact)
	if len(runes) < 2 {
		return false
	}
	hasCJK := false
	for _, r := range runes {
		if r >= 0x4E00 && r <= 0x9FFF {
			hasCJK = true
			break
		}
	}
	if !hasCJK && len(runes) < 4 {
		return false
	}
	return !protectedNames[compact]
}

// isTightMatch checks if candidate directory/key name strongly matches the normalized app name.
func isTightMatch(candidate, appToken string) bool {
	cLow := strings.ToLower(strings.TrimSpace(candidate))
	aLow := strings.ToLower(strings.TrimSpace(appToken))
	if cLow == "" || aLow == "" || protectedNames[cLow] {
		return false
	}
	if cLow == aLow {
		return true
	}
	cCompact := nonAlnumRe.ReplaceAllString(cLow, "")
	aCompact := nonAlnumRe.ReplaceAllString(aLow, "")
	if cCompact == "" || aCompact == "" || protectedNames[cCompact] {
		return false
	}
	return cCompact == aCompact
}

func isSafePathToDelete(p string) bool {
	clean := filepath.Clean(p)
	if len(clean) <= 3 { // e.g. C:\
		return false
	}
	low := strings.ToLower(clean)
	// Never delete Windows directory or system roots
	winDir := strings.ToLower(filepath.Clean(os.Getenv("SystemRoot")))
	if winDir != "" && (low == winDir || strings.HasPrefix(low, winDir+`\`)) {
		return false
	}
	// Never delete any well-known base directory itself
	forbiddenExact := []string{
		os.Getenv("ProgramFiles"),
		os.Getenv("ProgramFiles(x86)"),
		os.Getenv("ProgramData"),
		os.Getenv("LOCALAPPDATA"),
		os.Getenv("APPDATA"),
		os.Getenv("USERPROFILE"),
		os.Getenv("PUBLIC"),
		filepath.Join(os.Getenv("ProgramFiles"), "Common Files"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Common Files"),
		filepath.Join(os.Getenv("USERPROFILE"), "Desktop"),
		filepath.Join(os.Getenv("USERPROFILE"), "Documents"),
		filepath.Join(os.Getenv("USERPROFILE"), "Downloads"),
	}
	for _, f := range forbiddenExact {
		if f != "" && low == strings.ToLower(filepath.Clean(f)) {
			return false
		}
	}
	base := strings.ToLower(filepath.Base(clean))
	if protectedNames[base] {
		return false
	}
	return true
}

func measureDir(root string, maxFiles int) (int64, int) {
	var total int64
	var count int
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		count++
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		if count >= maxFiles {
			return fs.SkipAll
		}
		return nil
	})
	return total, count
}

func parseRegPath(fullPath, view string) (registry.Key, string, uint32, error) {
	var root registry.Key
	var sub string
	switch {
	case strings.HasPrefix(fullPath, `HKLM\`):
		root = registry.LOCAL_MACHINE
		sub = strings.TrimPrefix(fullPath, `HKLM\`)
	case strings.HasPrefix(fullPath, `HKCU\`):
		root = registry.CURRENT_USER
		sub = strings.TrimPrefix(fullPath, `HKCU\`)
	default:
		return 0, "", 0, fmt.Errorf("不支持的注册表根键: %s", fullPath)
	}
	var viewFlag uint32 = registry.WOW64_64KEY
	if view == "32" {
		viewFlag = registry.WOW64_32KEY
	}
	return root, sub, viewFlag, nil
}

func regKeyExists(fullPath, view string) bool {
	root, sub, viewFlag, err := parseRegPath(fullPath, view)
	if err != nil {
		return false
	}
	k, err := registry.OpenKey(root, sub, registry.QUERY_VALUE|viewFlag)
	if err != nil {
		return false
	}
	_ = k.Close()
	return true
}

func exportRegistryKey(fullPath, outFile string) error {
	cmd := exec.Command("reg.exe", "export", fullPath, outFile, "/y")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

func deleteRegistryTree(fullPath, view string) error {
	root, sub, viewFlag, err := parseRegPath(fullPath, view)
	if err != nil {
		return err
	}
	return deleteRegRecursive(root, sub, viewFlag)
}

func deleteRegRecursive(root registry.Key, sub string, viewFlag uint32) error {
	k, err := registry.OpenKey(root, sub, registry.ENUMERATE_SUB_KEYS|viewFlag)
	if err != nil {
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}
	children, _ := k.ReadSubKeyNames(-1)
	_ = k.Close()

	for _, c := range children {
		if err := deleteRegRecursive(root, sub+`\`+c, viewFlag); err != nil {
			return err
		}
	}
	return registry.DeleteKey(root, sub)
}
