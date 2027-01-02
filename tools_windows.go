package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"

	"winkit/internal/config"
	"winkit/internal/optimization"
)

func nanaAppID() string {
	apps, _ := mygo.Shell.InstalledApps()
	for _, a := range apps {
		if optimization.NanaApp(a.ID) {
			return a.ID
		}
	}
	return ""
}

func (OptimizationService) DefaultTools() []optimization.DefaultTool {
	tools := optimization.ReadTools(nanaAppID())
	for i := range tools {
		if tools[i].ID == "notepad3" {
			tools[i].Quick = app.store.Get().QuickNotepad3
		}
	}
	return tools
}

// The bridge accepts only tool/action IDs. A custom path must come from
// the native picker, never from a page argument.
func (OptimizationService) ToolAction(ctx context.Context, id, action string) error {
	if action == "settings" {
		var nana string
		if id == "nanazip" {
			nana = nanaAppID()
		}
		target, err := optimization.ToolSettings(id, nana)
		if err != nil {
			return err
		}
		if err = mygo.Shell.OpenExternal(target); err != nil && strings.Contains(target, "?") {
			return mygo.Shell.OpenExternal("ms-settings:defaultapps")
		}
		return err
	}
	name := map[string]string{"notepad3": "Notepad3", "nanazip": "NanaZip"}[id]
	if name == "" {
		return errors.New("不支持此默认工具")
	}
	switch action {
	case "download":
		if id == "notepad3" {
			return mygo.Shell.OpenExternal("https://rizonesoft.com/downloads/notepad3/")
		}
		if err := mygo.Shell.OpenExternal("ms-windows-store://pdp/?ProductId=9N8G7TSCL18R"); err != nil {
			return mygo.Shell.OpenExternal("https://apps.microsoft.com/detail/9N8G7TSCL18R")
		}
		return nil
	case "guide":
		if id == "notepad3" {
			return mygo.Shell.OpenExternal("https://github.com/rizonesoft/Notepad3/blob/master/readme/faq/FAQ.md#how-do-i-replace-windows-notepad-with-notepad3")
		}
	case "pick":
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: mygo.CallerWindow(ctx), Title: "选择 " + name + ".exe", ButtonLabel: "添加到默认应用", Filters: []mygo.FileFilter{{Name: name + ".exe", Extensions: []string{"exe"}}}})
		if err != nil || len(files) == 0 {
			return err
		}
		return optimization.ChangeTool(id, files[0], false, true)
	case "register", "unregister", "addMenu", "removeMenu":
		return optimization.ChangeTool(id, "", action == "addMenu" || action == "removeMenu", action == "register" || action == "addMenu")
	case "quickOn", "quickOff":
		if id != "notepad3" {
			break
		}
		if action == "quickOn" && optimization.EditorPath() == "" {
			return errors.New("未找到 Notepad3，请先选择程序")
		}
		_, err := app.store.Update(func(s *config.Settings) { s.QuickNotepad3 = action == "quickOn" })
		return err
	}
	return errors.New("不支持此工具操作")
}

func isWindowsNotepad(a mygo.InstalledApp) bool {
	id := strings.ToLower(a.ID)
	if strings.HasPrefix(id, "microsoft.windowsnotepad_8wekyb3d8bbwe!") || id == "microsoft.windows.notepad" {
		return true
	}
	root, err := windows.GetWindowsDirectory()
	if err != nil {
		return false
	}
	return strings.EqualFold(id, filepath.Join(root, "notepad.exe")) || strings.EqualFold(id, filepath.Join(root, "System32", "notepad.exe"))
}

func (a *winKitApp) launchTool(item mygo.InstalledApp) error {
	if isWindowsNotepad(item) && a.store.Get().QuickNotepad3 {
		// A removed portable editor must not break the stock Notepad entry.
		if path := optimization.EditorPath(); path != "" {
			return mygo.Shell.OpenPath(path)
		}
	}
	return mygo.Shell.LaunchApp(item)
}
