package uninstaller

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func LookupApp(kind AppKind, id string) (AppEntry, error) {
	var entries []AppEntry
	var err error
	switch kind {
	case KindWin32:
		entries, err = ListWin32Apps(true)
	case KindUWP:
		entries, err = ListUWPApps(true)
	default:
		return AppEntry{}, errors.New("无效的应用类型")
	}
	if err != nil {
		return AppEntry{}, err
	}
	for _, entry := range entries {
		if entry.ID == id {
			return entry, nil
		}
	}
	return AppEntry{}, errors.New("应用列表已变化，请刷新后重试")
}

func Selection(scan ScanResult, ids []string, recycle bool) (CleanRequest, error) {
	req := CleanRequest{AppName: scan.AppName, UseRecycleBin: recycle}
	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	for _, item := range scan.Items {
		if selected[item.ID] {
			item.Selected = true
			req.Items = append(req.Items, item)
		}
	}
	if len(ids) == 0 || len(ids) != len(req.Items) {
		return CleanRequest{}, errors.New("清理列表已失效，请重新确认")
	}
	return req, nil
}

// Check the same narrow machine locations that the scanner enumerates.
// An elevated helper must never operate in another account's HKCU or profile.
func validMachineKey(it LeftoverItem, appName string) bool {
	for _, src := range uninstallSources {
		if src.root != registry.LOCAL_MACHINE || src.viewLabel != it.RegistryView {
			continue
		}
		if key, ok := strings.CutPrefix(it.Path, `HKLM\`+src.subpath+`\`); ok {
			if key == "" || strings.ContainsAny(key, `\/`) {
				return false
			}
			k, err := registry.OpenKey(src.root, src.subpath+`\`+key, registry.QUERY_VALUE|src.accessView)
			if err != nil {
				return false
			}
			defer k.Close()
			return strings.TrimSpace(readRegString(k, "DisplayName")) == appName
		}
	}
	prefix := `HKLM\SOFTWARE\`
	if it.RegistryView == "32" {
		prefix += `WOW6432Node\`
	} else if it.RegistryView != "64" {
		return false
	}
	tail, ok := strings.CutPrefix(it.Path, prefix)
	parts := strings.Split(tail, `\`)
	if !ok || len(parts) > 2 || strings.Contains(tail, "/") || strings.EqualFold(parts[0], "WOW6432Node") {
		return false
	}
	if len(parts) == 2 && (parts[0] == "" || protectedNames[strings.ToLower(parts[0])]) {
		return false
	}
	name := normalizeAppName(appName)
	return isSearchableToken(name) && isTightMatch(parts[len(parts)-1], name)
}

func validMachineFile(it LeftoverItem, appName string) bool {
	path := it.Path
	if !filepath.IsAbs(path) || path != filepath.Clean(path) || !isSafePathToDelete(path) {
		return false
	}
	name := normalizeAppName(appName)
	if !isSearchableToken(name) {
		return false
	}
	for _, folder := range []*windows.KNOWNFOLDERID{windows.FOLDERID_CommonPrograms, windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86, windows.FOLDERID_ProgramData} {
		root, err := windows.KnownFolderPath(folder, 0)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(rel) || rel == "." || strings.Contains(rel, ":") {
			continue
		}
		parts := strings.Split(rel, `\`)
		leaf := filepath.Base(path)
		if folder == windows.FOLDERID_CommonPrograms {
			if len(parts) != 1 {
				continue
			}
			leaf = strings.TrimSuffix(leaf, filepath.Ext(leaf))
		}
		if len(parts) > 2 || !isTightMatch(leaf, name) {
			continue
		}
		// Do not follow junctions or symlinks in the selected path.
		for _, part := range parts {
			if part == "" || strings.TrimRight(part, " .") != part {
				return false
			}
			root = filepath.Join(root, part)
			p, err := windows.UTF16PtrFromString(root)
			if err != nil {
				return false
			}
			flags, err := windows.GetFileAttributes(p)
			if err != nil || flags&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
				return false
			}
		}
		return true
	}
	return false
}

func ValidMachineCleanup(req CleanRequest) bool {
	if len(req.Items) == 0 || req.AppName == "" {
		return false
	}
	for _, it := range req.Items {
		if !it.Selected {
			return false
		}
		switch it.Kind {
		case LeftoverRegistry:
			if !validMachineKey(it, req.AppName) {
				return false
			}
		case LeftoverFile, LeftoverDir:
			if !validMachineFile(it, req.AppName) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func requiresAdmin(it LeftoverItem) bool {
	if it.Kind == LeftoverRegistry {
		return strings.HasPrefix(it.Path, `HKLM\`)
	}
	// Request DELETE access only, without setting delete-on-close.
	p, err := windows.UTF16PtrFromString(it.Path)
	if err != nil {
		return false
	}
	h, err := windows.CreateFile(p, windows.DELETE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err == nil {
		windows.CloseHandle(h)
	}
	return errors.Is(err, windows.ERROR_ACCESS_DENIED)
}

// Backups are written by the original account, never by a privileged process
// to a caller-supplied directory. A failed export leaves the key untouched.
func CleanLeftovers(req CleanRequest, backupBase string, elevate func(CleanRequest) (CleanResult, error)) (CleanResult, error) {
	result := CleanResult{Errors: []CleanError{}}
	local := CleanRequest{AppName: req.AppName, UseRecycleBin: req.UseRecycleBin}
	machine := CleanRequest{AppName: req.AppName}
	for i, it := range req.Items {
		if !it.Selected {
			continue
		}
		if it.Kind == LeftoverRegistry {
			if result.BackupDir == "" {
				safe := strings.Trim(nonAlnumRe.ReplaceAllString(req.AppName, "_"), "_")
				if err := os.MkdirAll(backupBase, 0700); err != nil {
					return result, err
				}
				dir, err := os.MkdirTemp(backupBase, safe+"_"+time.Now().Format("20060102_150405")+"_")
				if err != nil {
					return result, err
				}
				result.BackupDir = dir
			}
			file := filepath.Join(result.BackupDir, fmt.Sprintf("backup_%02d.reg", i+1))
			if err := exportRegistryKey(it.Path, file); err != nil {
				result.Errors = append(result.Errors, CleanError{it.Path, "注册表备份失败，已保留原项"})
				continue
			}
		}
		if requiresAdmin(it) {
			if !ValidMachineCleanup(CleanRequest{AppName: req.AppName, Items: []LeftoverItem{it}}) {
				result.Errors = append(result.Errors, CleanError{it.Path, "无法确认此受保护项目属于该应用，已保留"})
				continue
			}
			if it.Kind != LeftoverRegistry {
				machine.UseRecycleBin = req.UseRecycleBin
			}
			machine.Items = append(machine.Items, it)
		} else {
			local.Items = append(local.Items, it)
		}
	}
	if len(machine.Items) > 0 {
		// Request consent before deleting anything, so cancellation keeps the selection intact.
		res, err := elevate(machine)
		if err != nil {
			return result, err
		}
		result.RemovedCount = res.RemovedCount
		result.FreedBytes = res.FreedBytes
		result.Errors = append(result.Errors, res.Errors...)
	}
	applyCleanup(local, &result)
	return result, nil
}

func ApplyMachineCleanup(req CleanRequest) CleanResult {
	var result CleanResult
	if !ValidMachineCleanup(req) {
		return CleanResult{Errors: []CleanError{{req.AppName, "受保护项目已变化，已停止清理"}}}
	}
	applyCleanup(req, &result)
	return result
}

func applyCleanup(req CleanRequest, result *CleanResult) {
	for _, it := range req.Items {
		var err error
		switch {
		case it.Kind == LeftoverRegistry:
			err = deleteRegistryTree(it.Path, it.RegistryView)
		case !isSafePathToDelete(it.Path):
			err = errors.New("受保护的系统路径，已拒绝删除")
		case req.UseRecycleBin:
			err = mygo.Shell.TrashItem(it.Path)
		default:
			err = os.RemoveAll(it.Path)
		}
		if err != nil {
			result.Errors = append(result.Errors, CleanError{it.Path, err.Error()})
			continue
		}
		result.RemovedCount++
		result.FreedBytes += it.SizeBytes
	}
}
