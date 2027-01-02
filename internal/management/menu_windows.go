package management

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	classes      = `SOFTWARE\Classes\`
	blocked      = versionKey + `Shell Extensions\Blocked`
	marker       = "WinKit"
	localOff     = "WinKit.Local:"
	inheritedOff = "WinKit.Inherit:"
)

var menuAreas = []struct{ class, label string }{
	{"*", "文件"}, {"Directory", "文件夹"}, {`Directory\Background`, "文件夹空白处"},
	{"DesktopBackground", "桌面"}, {"Drive", "驱动器"}, {"AllFilesystemObjects", "文件和文件夹"},
	{"Folder", "所有文件夹"}, {"lnkfile", "快捷方式"}, {"exefile", "应用程序"},
	{`SystemFileAssociations\image`, "图片"}, {`SystemFileAssociations\audio`, "音频"}, {`SystemFileAssociations\video`, "视频"},
}

// Only offer optional Windows commands. Never hide core file operations or
// infer the purpose of an unknown system command from an executable path.
var windowsVerbs = map[string]string{
	`DesktopBackground\Display`:            "显示设置",
	`DesktopBackground\Personalize`:        "个性化",
	`Folder\pintohome`:                     "固定到快速访问",
	`Drive\pintohome`:                      "固定到快速访问",
	`*\pintohomefile`:                      "固定到收藏夹",
	`SystemFileAssociations\image\print`:   "打印",
	`SystemFileAssociations\audio\Enqueue`: "添加到播放列表",
	`SystemFileAssociations\audio\Play`:    "播放",
}

var windowsHandlers = map[string]string{
	"{F3D06E7C-1E45-4A26-847E-F9FCDEE59BE0}": "复制为路径",
	"{7BA4C740-9E81-11CF-99D3-00AA004AE837}": "发送到",
	"{E2BF9676-5F8F-435C-97EB-11607A5BEDF7}": "共享",
	"{F81E9010-6EA4-11CE-A7FF-00AA003CA9F6}": "授予访问权限",
	"{3DAD6C5D-2167-4CAE-9914-F99E41C12CFA}": "包含到库中",
	"{470C0EBD-5D73-4D58-9CED-E91E22E23282}": "固定到开始屏幕",
	"{D969A300-E7FF-11D0-A93B-00A0C90F2719}": "新建",
	"{0BF754AA-C967-445C-AB3D-D8FDA9BAE7EF}": "下一张桌面背景",
	"{7AD84985-87B4-4A16-BE58-8B72A5B390F7}": "播放到设备",
	"{37EA3A21-7493-4208-A011-7F9EA79CE9F5}": "打开文件所在的位置",
}

func subkeys(root registry.Key, path string) []string {
	k, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(-1)
	return names
}

// Never offer to remove another program's or a policy's disabled state.
func menuState(root registry.Key, key, value string) (enabled, available bool) {
	k, err := registry.OpenKey(root, key, registry.QUERY_VALUE)
	if err != nil {
		return true, errors.Is(err, registry.ErrNotExist)
	}
	defer k.Close()
	s, _, err := k.GetStringValue(value)
	if errors.Is(err, registry.ErrNotExist) {
		return true, true
	}
	return false, err == nil && s == marker
}

func systemImage(path string) bool {
	dir, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return true
	}
	path = strings.Trim(path, `"`)
	return !filepath.IsAbs(path) || strings.HasPrefix(strings.ToLower(filepath.Clean(path)), strings.ToLower(dir)+`\`)
}

var accelerator = regexp.MustCompile(`\s*[\(（]&[[:alnum:]][\)）]`)

func menuTitle(label, fallback string) string {
	if strings.HasPrefix(label, "@") || label == "" {
		return fallback
	}
	label = accelerator.ReplaceAllString(label, "")
	label = strings.ReplaceAll(label, "&&", "\x00")
	label = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(label, "&", ""), "\x00", "&"))
	if label == "" {
		return fallback
	}
	return label
}

func menuItems(machineOnly bool) []item {
	var all []item
	if !machineOnly {
		if it, err := currentUnlock(); err == nil {
			all = append(all, it)
		}
	}
	restored := map[string]bool{}
	for _, area := range menuAreas {
		if !machineOnly {
			for _, verb := range subkeys(registry.CLASSES_ROOT, area.class+`\shell`) {
				name := windowsVerbs[area.class+`\`+verb]
				if name == "" {
					continue
				}
				key := area.class + `\shell\` + verb
				enabled, ok := menuState(registry.CLASSES_ROOT, key, "LegacyDisable")
				if !ok {
					continue
				}
				all = append(all, item{Entry: Entry{Name: name, Detail: verb, Scope: area.label, MenuType: "系统选项", Enabled: enabled}, root: registry.CURRENT_USER, key: classes + key, value: "LegacyDisable"})
			}
			for _, name := range subkeys(registry.CLASSES_ROOT, area.class+`\shellex\ContextMenuHandlers`) {
				it, ok := handlerItem(area.class, area.label, name)
				if !ok {
					continue
				}
				if it.key == blocked {
					if restored[it.value] {
						continue
					}
					restored[it.value] = true
				}
				all = append(all, it)
			}
		}
		for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
			if machineOnly && root != registry.LOCAL_MACHINE {
				continue
			}
			verbs := classes + area.class + `\shell`
			for _, verb := range subkeys(root, verbs) {
				if strings.EqualFold(verb, unlockVerb) || windowsVerbs[area.class+`\`+verb] != "" {
					continue
				}
				switch strings.ToLower(verb) {
				case "", "open", "opennewwindow", "opennewtab", "opennewprocess", "openas", "explore", "runas", "runasuser", "find", "print", "properties", "delete", "rename", "copy", "cut", "paste", "format", "eject", "cmd", "powershell", "pintohome", "openwith", "share":
					continue
				}
				key := verbs + `\` + verb
				cmd := readText(root, key+`\command`, "")
				if cmd == "" {
					continue
				}
				expanded, err := registry.ExpandString(cmd)
				if err != nil {
					continue
				}
				args, err := windows.DecomposeCommandLine(expanded)
				if err != nil || len(args) == 0 || systemImage(args[0]) {
					continue
				}
				enabled, available := menuState(root, key, "LegacyDisable")
				if !available {
					continue
				}
				name := readText(root, key, "MUIVerb")
				if name == "" {
					name = readText(root, key, "")
				}
				all = append(all, item{Entry: Entry{Name: menuTitle(name, verb), Detail: cmd, Scope: area.label, Enabled: enabled, MenuType: "应用命令"}, root: root, key: key, value: "LegacyDisable"})
			}
		}
	}
	return all
}

// Resolve each named handler at the exact menu location. Do not block its
// CLSID globally: other menus can use the same handler independently.
func handlerItem(class, label, name string) (item, bool) {
	path := class + `\shellex\ContextMenuHandlers\` + name
	raw := readText(registry.CLASSES_ROOT, path, "")
	original := strings.TrimPrefix(strings.TrimPrefix(raw, localOff), inheritedOff)
	if len(original) != 38 || original[0] != '{' || original[37] != '}' {
		return item{}, false
	}
	guid, err := windows.GUIDFromString(original)
	if err != nil {
		return item{}, false
	}
	id := strings.ToUpper(guid.String())
	if enabled, _ := menuState(registry.LOCAL_MACHINE, blocked, id); !enabled {
		return item{}, false
	}
	enabled, ok := menuState(registry.CURRENT_USER, blocked, id)
	if !ok {
		return item{}, false
	}
	title := windowsHandlers[id]
	typ := "系统选项"
	dll := readText(registry.CLASSES_ROOT, `CLSID\`+id+`\InprocServer32`, "")
	if title == "" {
		expanded, err := registry.ExpandString(dll)
		if err != nil || systemImage(expanded) {
			return item{}, false
		}
		typ = "扩展菜单"
		title = name
		if strings.HasPrefix(name, "{") {
			title = menuTitle(readText(registry.CLASSES_ROOT, `CLSID\`+id, ""), filepath.Base(expanded))
		}
	}
	if !enabled {
		// Retain a way back from an older WinKit global block, never create one.
		return item{Entry: Entry{Name: title, Detail: dll, Scope: "全部位置", MenuType: "恢复旧版隐藏项"}, root: registry.CURRENT_USER, key: blocked, value: id}, true
	}
	if strings.HasPrefix(name, "{") {
		return item{}, false
	}
	return item{Entry: Entry{Name: title, Detail: dll, Scope: label, MenuType: typ, Enabled: raw == original}, root: registry.CURRENT_USER, key: classes + path, handler: original}, true
}

var errMenuChanged = errors.New("菜单项已被其他程序更改，请刷新后重试")

func setMenu(it item, enabled bool) error {
	if it.key == unlockKey && it.root == registry.CURRENT_USER {
		err := setUnlock(it, enabled)
		if err == nil {
			windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify").Call(0x08000000, 0, 0, 0)
		}
		return err
	}
	var k registry.Key
	var err error
	const access = registry.SET_VALUE | registry.QUERY_VALUE
	if !enabled && it.root == registry.CURRENT_USER && it.key != blocked {
		k, _, err = registry.CreateKey(it.root, it.key, access)
	} else {
		k, err = registry.OpenKey(it.root, it.key, access)
	}
	if err != nil {
		return err
	}
	defer k.Close()
	value, _, err := k.GetStringValue(it.value)
	if it.handler != "" {
		return setHandler(k, it, enabled, value, err)
	}
	if enabled && err == nil && value == marker {
		return k.DeleteValue(it.value)
	}
	if !enabled && it.key != blocked && errors.Is(err, registry.ErrNotExist) {
		return k.SetStringValue(it.value, marker)
	}
	return errMenuChanged
}

// Shadow machine registrations for this user only. Removing the override
// on restore lets Windows use the current machine registration again.
func setHandler(k registry.Key, it item, enabled bool, raw string, err error) error {
	if it.root != registry.CURRENT_USER {
		return errMenuChanged
	}
	if enabled && err == nil {
		switch raw {
		case inheritedOff + it.handler:
			return k.DeleteValue("")
		case localOff + it.handler:
			return k.SetStringValue("", it.handler)
		}
	}
	if !enabled {
		if errors.Is(err, registry.ErrNotExist) && readText(registry.LOCAL_MACHINE, it.key, "") == it.handler {
			return k.SetStringValue("", inheritedOff+it.handler)
		}
		if err == nil && raw == it.handler {
			return k.SetStringValue("", localOff+it.handler)
		}
	}
	return errMenuChanged
}
