package management

import (
	"crypto/rand"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestMenuTitle(t *testing.T) {
	for raw, want := range map[string]string{"播放(&P)": "播放", "加入队列（&E）": "加入队列", "&Open": "Open", "A && B": "A & B", "@shell32.dll,-1": "备用名称"} {
		if got := menuTitle(raw, "备用名称"); got != want {
			t.Errorf("%s: got %s", raw, got)
		}
	}
}

// Exercise the same handler registered at two independent scratch locations.
func TestMenuLocationIsolation(t *testing.T) {
	const guid = "{F3D06E7C-1E45-4A26-847E-F9FCDEE59BE0}"
	var options []item
	for _, label := range []string{"文件", "文件夹"} {
		class := "WinKitTest-" + rand.Text()
		path := classes + class
		for _, part := range []string{"", "shellex", "ContextMenuHandlers", "Example"} {
			if part != "" {
				path += `\` + part
			}
			k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
			if err != nil {
				t.Fatal(err)
			}
			defer registry.DeleteKey(registry.CURRENT_USER, path)
			if part == "Example" {
				err = k.SetStringValue("", guid)
			}
			k.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		it, ok := handlerItem(class, label, "Example")
		if !ok || it.key == blocked {
			t.Skip("handler blocked outside test")
		}
		if !it.Enabled || it.Name != "复制为路径" || it.key != path {
			t.Fatal("incorrect menu registration")
		}
		it.identify("menu")
		options = append(options, it)
	}
	first, second := options[0], options[1]
	if first.ID == second.ID {
		t.Fatal("registrations collapsed")
	}
	if err := setMenu(first, false); err != nil {
		t.Fatal(err)
	}
	if readText(first.root, first.key, "") != localOff+guid || readText(second.root, second.key, "") != guid {
		t.Fatal("menu change affected another location")
	}
	if err := setMenu(first, true); err != nil || readText(first.root, first.key, "") != guid {
		t.Fatal("restore", err)
	}
	k, err := registry.OpenKey(first.root, first.key, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if err = k.SetStringValue("", inheritedOff+guid); err != nil {
		t.Fatal(err)
	}
	if err = setMenu(first, true); err != nil || readText(first.root, first.key, "") != "" {
		t.Fatal("failed to remove override")
	}
	if err = k.SetStringValue("", "other"); err != nil {
		t.Fatal(err)
	}
	if setMenu(first, true) == nil || setMenu(first, false) == nil || readText(first.root, first.key, "") != "other" {
		t.Fatal("changed external registration")
	}
}
