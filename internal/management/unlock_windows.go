package management

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	UnlockFlag  = "--unlock"
	unlockVerb  = "WinKit.Unlock"
	unlockKey   = classes + `*\shell\` + unlockVerb
	unlockTitle = "WinKit 解除占用"
)

func unlockCommand(exe string) string {
	return `"` + exe + `" ` + UnlockFlag + ` "%1"`
}

// This entry is also available on portable builds before registration.
func unlockEntry(key, exe string) (item, error) {
	enabled, available := menuState(registry.CURRENT_USER, key, "LegacyDisable")
	if !available {
		return item{}, errMenuChanged
	}
	current := readText(registry.CURRENT_USER, key+`\command`, "")
	if current != "" && !strings.EqualFold(current, unlockCommand(exe)) {
		// A portable copy may have moved. Only replace our own known command.
		args, err := windows.DecomposeCommandLine(current)
		if err != nil || len(args) != 3 || !strings.EqualFold(filepath.Base(args[0]), "WinKit.exe") || args[1] != UnlockFlag || args[2] != "%1" {
			return item{}, errMenuChanged
		}
		enabled = false
	}
	it := item{Entry: Entry{Name: unlockTitle, Scope: "文件", Detail: exe, Enabled: enabled && current != "", MenuType: "WinKit"}, root: registry.CURRENT_USER, key: key, value: "LegacyDisable"}
	it.identify("menu")
	return it, nil
}

func currentUnlock() (item, error) {
	exe, err := os.Executable()
	if err != nil {
		return item{}, err
	}
	return unlockEntry(unlockKey, exe)
}

func UnlockMenu() (Entry, error) {
	mu.Lock()
	defer mu.Unlock()
	it, err := currentUnlock()
	return it.Entry, err
}

func setUnlock(it item, enabled bool) error {
	fresh, err := unlockEntry(it.key, it.Detail)
	if err != nil {
		return err
	}
	if fresh.Enabled == enabled {
		return nil
	}
	const access = registry.QUERY_VALUE | registry.SET_VALUE
	k, _, err := registry.CreateKey(registry.CURRENT_USER, it.key, access|registry.CREATE_SUB_KEY)
	if err != nil {
		return err
	}
	defer k.Close()
	if !enabled {
		return k.SetStringValue("LegacyDisable", marker)
	}
	for _, field := range [][2]string{{"MUIVerb", unlockTitle}, {"Icon", `"` + it.Detail + `",0`}, {"MultiSelectModel", "Single"}} {
		if err := k.SetStringValue(field[0], field[1]); err != nil {
			return err
		}
	}
	command, _, err := registry.CreateKey(k, "command", registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer command.Close()
	if err := command.SetStringValue("", unlockCommand(it.Detail)); err != nil {
		return err
	}
	value, _, err := k.GetStringValue("LegacyDisable")
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil || value != marker {
		return errMenuChanged
	}
	return k.DeleteValue("LegacyDisable")
}
