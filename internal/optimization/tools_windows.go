package optimization

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Only WinKit's own per-user handlers are writable. Windows owns the user's
// choice of handler for each extension.
type FileAssociation struct {
	Extension string `json:"extension"`
	Handler   string `json:"handler"`
	Default   bool   `json:"isDefault"`
}

type DefaultTool struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Path         string            `json:"path"`
	Version      string            `json:"version,omitempty"`
	Installed    bool              `json:"installed"`
	Packaged     bool              `json:"packaged"`
	Registered   bool              `json:"registered"`
	InUse        bool              `json:"inUse"`
	Menu         bool              `json:"menu"`
	ExternalMenu bool              `json:"externalMenu"`
	Quick        bool              `json:"quick"`
	Files        []FileAssociation `json:"files"`
}

type toolSpec struct {
	id, name   string
	extensions []string
}

var tools = []toolSpec{
	{"notepad3", "Notepad3", []string{".txt", ".log", ".ini", ".json", ".md", ".yaml"}},
	{"nanazip", "NanaZip", []string{".zip", ".7z", ".rar", ".tar", ".gz", ".xz"}},
}

func lookupTool(id string) (toolSpec, error) {
	for _, t := range tools {
		if t.id == id {
			return t, nil
		}
	}
	return toolSpec{}, errors.New("不支持此默认工具")
}

const (
	regApps     = `Software\RegisteredApplications`
	classesPath = `HKCU\Software\Classes\`
)

func (t toolSpec) prog() string    { return "WinKit." + t.name + ".File" }
func (t toolSpec) label() string   { return t.name + " (WinKit)" }
func (t toolSpec) caps() string    { return `Software\WinKit\DefaultTools\` + t.name + `\Capabilities` }
func (t toolSpec) menuKey() string { return classesPath + `*\shell\WinKit.` + t.name }
func (t toolSpec) managedCommand(menu bool) string {
	if menu {
		return t.menuKey() + `\command`
	}
	return classesPath + t.prog() + `\shell\open\command`
}

func regText(root registry.Key, key, name string) string {
	k, e := registry.OpenKey(root, key, registry.QUERY_VALUE)
	if e != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue(name)
	return v
}
func commandExe(cmd string) string {
	if cmd == "" {
		return ""
	}
	args, e := windows.DecomposeCommandLine(cmd)
	if e != nil || len(args) == 0 {
		return ""
	}
	return args[0]
}

func (t toolSpec) valid(path string) bool {
	if !filepath.IsAbs(path) || strings.HasPrefix(path, `\\`) || !strings.EqualFold(filepath.Base(path), t.name+".exe") || strings.ContainsAny(path, "\"%") {
		return false
	}
	info, e := os.Stat(path)
	return e == nil && info.Mode().IsRegular() && info.Size() > 0
}

func EditorPath() string { return tools[0].detect() }

func (t toolSpec) managedPath(menu bool) string {
	return commandExe(regText(registry.CURRENT_USER, strings.TrimPrefix(t.managedCommand(menu), `HKCU\`), ""))
}

func (t toolSpec) detect() string {
	// A missing portable selection needs repair, not a silent switch to another installation.
	if selected := t.managedPath(false); selected != "" {
		if t.valid(selected) {
			return selected
		}
		return ""
	}
	exe := t.name + ".exe"
	for _, p := range []string{
		commandExe(regText(registry.CLASSES_ROOT, `Applications\`+exe+`\shell\open\command`, "")),
		regText(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\App Paths\`+exe, ""),
		regText(registry.LOCAL_MACHINE, `Software\Microsoft\Windows\CurrentVersion\App Paths\`+exe, ""),
		filepath.Join(os.Getenv("ProgramFiles"), t.name, exe),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), t.name, exe),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", t.name, exe),
		t.managedPath(true),
	} {
		if t.valid(p) {
			return p
		}
	}
	return ""
}

func toolVersion(path string) string {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 || size > 4<<20 {
		return ""
	}
	buf := make([]byte, size)
	block := unsafe.Pointer(&buf[0])
	if windows.GetFileVersionInfo(path, 0, size, block) != nil {
		return ""
	}
	var info *windows.VS_FIXEDFILEINFO
	var n uint32
	if windows.VerQueryValue(block, `\`, unsafe.Pointer(&info), &n) != nil || info == nil || n < uint32(unsafe.Sizeof(*info)) {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d.%d", info.FileVersionMS>>16, info.FileVersionMS&0xffff, info.FileVersionLS>>16, info.FileVersionLS&0xffff)
}

func (t toolSpec) nativeMenu(path string) bool {
	if path == "" {
		return false
	}
	const base = `*\shell`
	k, err := registry.OpenKey(registry.CLASSES_ROOT, base, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return false
	}
	defer k.Close()
	keys, _ := k.ReadSubKeyNames(-1)
	for _, sub := range keys {
		if strings.EqualFold(sub, "WinKit."+t.name) {
			continue
		}
		key := base + `\` + sub
		if strings.EqualFold(commandExe(regText(registry.CLASSES_ROOT, key+`\command`, "")), path) {
			h, e := registry.OpenKey(registry.CLASSES_ROOT, key, registry.QUERY_VALUE)
			if e != nil {
				continue
			}
			_, _, disabled := h.GetValue("LegacyDisable", nil)
			_, _, hidden := h.GetValue("ProgrammaticAccessOnly", nil)
			h.Close()
			if errors.Is(disabled, registry.ErrNotExist) && errors.Is(hidden, registry.ErrNotExist) {
				return true
			}
		}
	}
	return false
}

var assocQuery = windows.NewLazySystemDLL("shlwapi.dll").NewProc("AssocQueryStringW")

const (
	assocExe      = 2
	assocFriendly = 4
	assocProg     = 20
	assocAppID    = 21
)

// Query the effective ProgID as well as the displayed application. The same
// executable may be associated by the original installer or by WinKit.
func assoc(ext string, kind uintptr) string {
	name, _ := windows.UTF16PtrFromString(ext)
	var buf [4096]uint16
	n := uint32(len(buf))
	hr, _, _ := assocQuery.Call(0, kind, uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if hr != 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:])
}

func NanaApp(id string) bool {
	family, app, ok := strings.Cut(strings.ToLower(id), "!")
	return ok && app != "" && strings.HasPrefix(family, "40174mourinaruto.nanazip_")
}

func (t toolSpec) used(ext string) bool {
	// Keep an explicitly selected handler even if Windows cannot resolve it
	// while its portable executable is disconnected.
	if strings.EqualFold(assoc(ext, assocProg), t.prog()) {
		return true
	}
	key := `Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\` + ext + `\UserChoice`
	return strings.EqualFold(regText(registry.CURRENT_USER, key, "ProgId"), t.prog())
}

func (t toolSpec) state(nana string) DefaultTool {
	d := DefaultTool{ID: t.id, Name: t.name, Path: t.detect()}
	d.Registered = strings.EqualFold(regText(registry.CURRENT_USER, regApps, t.label()), t.caps())
	d.Menu = regText(registry.CURRENT_USER, strings.TrimPrefix(t.managedCommand(true), `HKCU\`), "") != ""
	d.ExternalMenu = t.nativeMenu(d.Path)
	if t.id == "nanazip" && NanaApp(nana) && !d.Registered && !d.Menu {
		d.Packaged = true
		d.Path = "shell:AppsFolder\\" + nana
	}
	d.Installed = d.Path != ""
	if d.Installed && !d.Packaged {
		d.Version = toolVersion(d.Path)
	}
	for _, ext := range t.extensions {
		exe := assoc(ext, assocExe)
		handler := assoc(ext, assocFriendly)
		if handler == "" && exe != "" {
			handler = filepath.Base(exe)
		}
		match := strings.EqualFold(filepath.Base(exe), t.name+".exe")
		if t.id == "nanazip" && (NanaApp(assoc(ext, assocAppID)) || strings.EqualFold(handler, t.name)) {
			match = true
		}
		if handler == "" && match {
			handler = t.name
		}
		d.Files = append(d.Files, FileAssociation{Extension: ext, Handler: handler, Default: match})
		d.InUse = d.InUse || t.used(ext)
	}
	return d
}

func ReadTools(nana string) []DefaultTool {
	toolMu.Lock()
	defer toolMu.Unlock()
	return []DefaultTool{tools[0].state(nana), tools[1].state(nana)}
}

func ToolSettings(id, nana string) (string, error) {
	const base = "ms-settings:defaultapps"
	if id == "system" {
		return base, nil
	}
	t, e := lookupTool(id)
	if e != nil {
		return "", e
	}
	if windows.RtlGetVersion().BuildNumber < 22000 {
		return base, nil
	}
	if strings.EqualFold(regText(registry.CURRENT_USER, regApps, t.label()), t.caps()) {
		return base + "?registeredAppUser=" + url.PathEscape(t.label()), nil
	}
	if id == "nanazip" && NanaApp(nana) {
		return base + "?registeredAUMID=" + url.PathEscape(nana), nil
	}
	return base, nil
}

func (t toolSpec) entries(path string, menu bool) []edit {
	cmd := `"` + path + `" "%1"`
	icon := `"` + path + `",0`
	if menu {
		key := t.menuKey()
		title := "用 " + t.name + " 打开"
		if t.id == "notepad3" {
			title = "用 Notepad3 编辑"
		}
		return []edit{{key, "MUIVerb", title}, {key, "Icon", icon}, {key, "MultiSelectModel", "Single"}, {t.managedCommand(true), "", cmd}}
	}
	key := classesPath + t.prog()
	caps := `HKCU\` + t.caps()
	entries := []edit{
		{key, "", t.name + " 文件"}, {key + `\DefaultIcon`, "", icon},
		{key + `\Application`, "ApplicationName", t.label()},
		{t.managedCommand(false), "", cmd},
		{caps, "ApplicationName", t.label()}, {caps, "ApplicationIcon", icon},
		{caps, "ApplicationDescription", "使用 " + t.name + " 打开文件"},
	}
	for _, ext := range t.extensions {
		entries = append(entries, edit{caps + `\FileAssociations`, ext, t.prog()})
	}
	return append(entries, edit{`HKCU\` + regApps, t.label(), t.caps()})
}

func (t toolSpec) change(s store, path string, menu, enable bool) error {
	existing, err := s.read(t.managedCommand(menu), "")
	if err != nil {
		return err
	}
	cmd, _ := existing.(string)
	prev := commandExe(cmd)
	if existing != nil && (!strings.EqualFold(filepath.Base(prev), t.name+".exe") || cmd != `"`+prev+`" "%1"`) {
		return errors.New("此项已被其他程序修改，已停止操作")
	}
	before := t.entries(prev, menu)
	next := t.entries(path, menu)
	for i, op := range before {
		v, e := s.read(op.path, op.name)
		if e != nil {
			return e
		}
		if v != nil && (existing == nil || v != op.value) {
			return errors.New("检测到外部修改，请检查后再试")
		}
		if !enable {
			next[i].value = nil
		}
	}
	if !enable && existing == nil {
		return nil
	}
	return apply(s, next...)
}

// Remove only empty leaves inside the two private namespaces. Never prune
// RegisteredApplications or any application-provided menu keys.
func (t toolSpec) prune(menu bool) {
	base := classesPath + t.prog()
	caps := `HKCU\` + t.caps()
	paths := []string{base + `\shell\open\command`, base + `\shell\open`, base + `\shell`, base + `\Application`, base + `\DefaultIcon`, base, caps + `\FileAssociations`, caps}
	if menu {
		paths = []string{t.managedCommand(true), t.menuKey()}
	}
	for _, p := range paths {
		root, path := splitRoot(p)
		k, err := registry.OpenKey(root, path, registry.READ)
		if err != nil {
			continue
		}
		info, err := k.Stat()
		k.Close()
		if err == nil && info.SubKeyCount == 0 && info.ValueCount == 0 {
			_ = registry.DeleteKey(root, path)
		}
	}
}

var toolMu sync.Mutex

func ChangeTool(id, path string, menu, enable bool) error {
	toolMu.Lock()
	defer toolMu.Unlock()
	t, e := lookupTool(id)
	if e != nil {
		return e
	}
	if enable {
		if path == "" {
			path = t.detect()
		}
		if !t.valid(path) {
			return fmt.Errorf("请选择本机的 %s.exe", t.name)
		}
		if !menu {
			if current := t.managedPath(true); current != "" && !strings.EqualFold(path, current) {
				return errors.New("更换程序前，请先关闭 WinKit 添加的右键菜单")
			}
		}
		if menu && t.nativeMenu(path) {
			return errors.New("软件已提供右键菜单，无需重复添加")
		}
	} else if !menu {
		for _, ext := range t.extensions {
			if t.used(ext) {
				return fmt.Errorf("请先在 Windows 默认应用中为 %s 选择其他应用", ext)
			}
		}
	}
	if err := t.change(machine{}, path, menu, enable); err != nil {
		return err
	}
	if !enable {
		t.prune(menu)
	}
	changeNotify.Call(0x08000000, 0x1000, 0, 0)
	return nil
}
