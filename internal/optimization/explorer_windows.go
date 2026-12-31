package optimization

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"

	"winkit/internal/sysutil"
)

const (
	searchPolicy = `SOFTWARE\Policies\Microsoft\Windows\Windows Search`
	searchPath   = `HKCU\Software\Microsoft\Windows\CurrentVersion\Search`
	explorerKey  = `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer`
	advanced     = explorerKey + `\Advanced`
	shellIcons   = `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\Shell Icons`
	contextMenu  = `HKCU\Software\Classes\CLSID\{86ca1aa0-34aa-4e8b-a509-50c905bae2a2}\InprocServer32`
	overlayFile  = "winkit-transparent.ico"
)

type ExplorerOption struct {
	ID              string `json:"id"`
	Value           int    `json:"value"`
	Admin           bool   `json:"admin"`
	Disabled        string `json:"disabled,omitempty"`
	TaskbarSettings bool   `json:"taskbarSettings,omitempty"`
}

type ExplorerState struct {
	IsAdmin bool             `json:"isAdmin"`
	Options []ExplorerOption `json:"options"`
}

type optionSpec struct {
	id, path, name string
	// The UI only sends the index into this closed list of registry values.
	values   []any
	fallback int
	minBuild uint32
}

var (
	normal          = []any{uint32(0), uint32(1)}
	inverse         = []any{uint32(1), uint32(0)}
	explorerOptions = []optionSpec{
		{"extensions", advanced, "HideFileExt", inverse, 0, 0},
		{"fullPath", explorerKey + `\CabinetState`, "FullPath", normal, 0, 0},
		{"hidden", advanced, "Hidden", []any{uint32(2), uint32(1)}, 0, 0},
		{"protect", advanced, "ShowSuperHidden", inverse, 1, 0},
		{"iconsOnly", advanced, "IconsOnly", normal, 0, 0},
		{"emptyDrives", advanced, "HideDrivesWithNoMedia", inverse, 0, 0},
		{"recent", explorerKey, "ShowRecent", normal, 1, 0},
		{"frequent", explorerKey, "ShowFrequent", normal, 1, 0},
		{"cloud", explorerKey, "ShowCloudFilesInQuickAccess", normal, 1, 22000},
		{"launch", advanced, "LaunchTo", []any{uint32(1), uint32(2), uint32(3)}, 1, 0},
		{"arrow", shellIcons, "29", []any{nil, overlayFile}, 0, 0},
		{"suffix", explorerKey + `\NamingTemplates`, "ShortcutNameTemplate", []any{nil, "%s.lnk"}, 0, 0},
		{"shield", shellIcons, "77", []any{nil, overlayFile}, 0, 0},
		{"menu", contextMenu, "", []any{nil, ""}, 0, 22000},
		{"oneDrive", `SOFTWARE\Policies\Microsoft\Windows\OneDrive`, "DisableFileSyncNGSC", normal, 0, 0},
		{"search", searchPath, "SearchboxTaskbarMode", []any{uint32(0), uint32(1), uint32(2), uint32(3)}, 1, 0},
		{"autoHide", "", "", normal, 0, 0},
		{"taskView", advanced, "ShowTaskViewButton", normal, 1, 0},
		{"align", advanced, "TaskbarAl", normal, 1, 22000},
		{"seconds", advanced, "ShowSecondsInSystemClock", normal, 0, 22621},
		{"combine", advanced, "TaskbarGlomLevel", []any{uint32(0), uint32(1), uint32(2)}, 0, 0},
	}
)

// Remember a refusal for this process, including systems with backported
// protections. Access is serialized by the same mutex as Explorer changes.
var searchDenied bool
var errSearchSettings = errors.New("请在 Windows 任务栏设置中更改搜索按钮")

// Never probe a protected preference by attempting to write its current value.
func (machine) searchInSettings(build uint32) bool {
	if searchDenied {
		return true
	}
	if build < 26100 {
		return false
	}
	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return true
	}
	defer windows.CloseServiceHandle(manager)
	name, _ := windows.UTF16PtrFromString("UCPD")
	service, err := windows.OpenService(manager, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST)
	}
	defer windows.CloseServiceHandle(service)
	var status windows.SERVICE_STATUS
	return windows.QueryServiceStatus(service, &status) != nil || status.CurrentState == windows.SERVICE_RUNNING
}

type desktop interface {
	searchInSettings(build uint32) bool
	store
	autoHide() (bool, error)
	setAutoHide(bool) error
}

func (d optionSpec) read(s desktop, build uint32) ExplorerOption {
	o := ExplorerOption{ID: d.id, Admin: d.path != "" && !strings.HasPrefix(d.path, `HKCU\`)}
	if build < d.minBuild || d.id == "combine" && build >= 22000 && build < 22621 {
		o.Disabled = "当前系统版本不支持"
		return o
	}
	if d.id == "autoHide" {
		hide, err := s.autoHide()
		if err != nil {
			o.Disabled = "未检测到任务栏"
		} else if hide {
			o.Value = 1
		}
		return o
	}
	if d.id == "search" {
		// A configured SearchOnTaskbarMode policy takes precedence over the
		// user's preference. Its last two options use the opposite ordering.
		policy, err := s.read(searchPolicy, "SearchOnTaskbarMode")
		if err != nil {
			o.Disabled = "无法读取搜索策略"
			return o
		}
		if policy != nil {
			names := [...]string{"隐藏", "仅搜索图标", "图标和标签", "搜索框"}
			o.Disabled = "由系统策略管理"
			if n, ok := policy.(uint32); ok && n < uint32(len(names)) {
				o.Disabled = names[n] + " · 由策略管理"
			}
			return o
		}
		o.TaskbarSettings = s.searchInSettings(build)
	}
	raw, err := s.read(d.path, d.name)
	if err != nil {
		o.Disabled = "无法读取设置"
		return o
	}
	o.Value = d.fallback
	if raw != nil {
		if str, ok := raw.(string); ok && d.path == shellIcons && strings.EqualFold(filepath.Base(strings.TrimSuffix(str, ",0")), overlayFile) {
			raw = overlayFile
		}
		o.Disabled = "已有自定义设置，已保留"
		for i, choice := range d.values {
			if choice == raw {
				o.Value = i
				o.Disabled = ""
				break
			}
		}
	}
	return o
}

func getExplorer(s desktop, build uint32, admin bool) ExplorerState {
	state := ExplorerState{IsAdmin: admin}
	for _, d := range explorerOptions {
		state.Options = append(state.Options, d.read(s, build))
	}
	return state
}

func ReadExplorer() ExplorerState {
	mu.Lock()
	defer mu.Unlock()
	return getExplorer(machine{}, windows.RtlGetVersion().BuildNumber, sysutil.IsElevated())
}

func changeExplorer(s desktop, build uint32, admin bool, id string, index int) error {
	for _, d := range explorerOptions {
		if d.id != id {
			continue
		}
		if index < 0 || index >= len(d.values) {
			return errors.New("无效的选项值")
		}
		before := d.read(s, build)
		if before.Disabled != "" {
			return errors.New(before.Disabled)
		}
		if before.TaskbarSettings {
			return errSearchSettings
		}
		if before.Admin && !admin {
			return errors.New("该选项需要管理员权限")
		}
		if before.Value == index {
			return nil
		}
		if id == "autoHide" {
			return s.setAutoHide(index == 1)
		}
		target := d.values[index]
		if d.path == shellIcons && index == 1 {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			icon := filepath.Join(filepath.Dir(exe), overlayFile)
			if _, err := os.Stat(icon); err != nil {
				return errors.New("缺少透明图标文件，请使用完整安装包")
			}
			target = icon + ",0"
		}
		if err := apply(s, edit{d.path, d.name, target}); err != nil {
			if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				if id == "search" {
					return errSearchSettings
				}
				return fmt.Errorf("系统限制了此选项，请在 Windows 设置中调整")
			}
			return err
		}
		return nil
	}
	return errors.New("未知的 Explorer 设置")
}

func ChangeExplorer(id string, index int) (ExplorerState, error) {
	mu.Lock()
	defer mu.Unlock()
	build, admin := windows.RtlGetVersion().BuildNumber, sysutil.IsElevated()
	if err := changeExplorer(machine{}, build, admin, id, index); err != nil {
		if errors.Is(err, errSearchSettings) {
			searchDenied = true
			return getExplorer(machine{}, build, admin), nil
		}
		return ExplorerState{}, err
	}
	notifyExplorer()
	return getExplorer(machine{}, build, admin), nil
}
