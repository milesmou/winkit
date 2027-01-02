package management

import (
	"crypto/rand"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func TestUnlockRegistration(t *testing.T) {
	const exe = `C:\工具 箱\WinKit.exe`
	const file = `D:\测试\文件 & 100% #1.txt`
	key := `Software\WinKitTest-` + rand.Text()
	defer registry.DeleteKey(registry.CURRENT_USER, key)
	defer registry.DeleteKey(registry.CURRENT_USER, key+`\command`)
	it, err := unlockEntry(key, exe)
	if err != nil || it.Enabled || it.Machine {
		t.Fatal("not initially unregistered", err)
	}
	for _, enabled := range []bool{true, false, true} {
		if err := setUnlock(it, enabled); err != nil {
			t.Fatal(err)
		}
		fresh, err := unlockEntry(key, exe)
		if err != nil || fresh.Enabled != enabled || fresh.ID != it.ID {
			t.Fatal("incorrect menu state", enabled, err)
		}
	}
	cmd := readText(registry.CURRENT_USER, key+`\command`, "")
	args, err := windows.DecomposeCommandLine(strings.Replace(cmd, "%1", file, 1))
	if err != nil || len(args) != 3 || args[0] != exe || args[1] != UnlockFlag || args[2] != file {
		t.Fatal("command quoting", args, err)
	}
	if readText(registry.CURRENT_USER, key, "MultiSelectModel") != "Single" {
		t.Fatal("multi-select allowed")
	}
	const moved = `D:\便携\WinKit.exe`
	changed, err := unlockEntry(key, moved)
	if err != nil || changed.Enabled {
		t.Fatal("incorrect moved state")
	}
	if err := setUnlock(changed, true); err != nil {
		t.Fatal(err)
	}
	if got := readText(registry.CURRENT_USER, key+`\command`, ""); got != unlockCommand(moved) {
		t.Fatal(got)
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, key+`\command`, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if err = k.SetStringValue("", "other"); err != nil {
		t.Fatal(err)
	}
	if setUnlock(changed, false) == nil {
		t.Fatal("unexpectedly altered a foreign registration")
	}
}
