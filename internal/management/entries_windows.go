// Package management enumerates registered items and changes only their enabled state.
package management

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type Entry struct {
	MenuType string `json:"menuType,omitempty"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Detail   string `json:"detail"`
	Scope    string `json:"scope"`
	Enabled  bool   `json:"enabled"`
	Machine  bool   `json:"machine"`
}

type item struct {
	Entry
	root       registry.Key
	key, value string
	handler    string
	state      []byte
}

var ErrAdmin = errors.New("此项需要管理员授权")
var mu sync.Mutex

func (it *item) identify(kind string) {
	it.Machine = it.root == registry.LOCAL_MACHINE
	// Include the source command so a changed registration needs a new selection.
	it.ID = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s|%v|%s\x00%s\x00%s", kind, it.root, it.key, it.value, it.Detail+"\x00"+it.handler))))
}

func items(kind string, machineOnly bool) ([]item, error) {
	var all []item
	switch kind {
	case "menu":
		all = menuItems(machineOnly)
	case "startup":
		all = startupItems(machineOnly)
	default:
		return nil, errors.New("未知管理类别")
	}
	for i := range all {
		all[i].identify(kind)
	}
	return all, nil
}

func List(kind string) ([]Entry, error) {
	mu.Lock()
	defer mu.Unlock()
	all, err := items(kind, false)
	out := make([]Entry, 0, len(all))
	for _, it := range all {
		out = append(out, it.Entry)
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, err
}

// Resolve the ID again, including inside the elevated process. Neither registry
// paths nor command lines are accepted from the UI or delegated to the helper.
func Set(kind, id string, enabled, admin, machineOnly bool) error {
	mu.Lock()
	defer mu.Unlock()
	all, err := items(kind, machineOnly)
	if err != nil {
		return err
	}
	for _, it := range all {
		if it.ID != id || (machineOnly && !it.Machine) {
			continue
		}
		if it.Enabled == enabled {
			return nil
		}
		if it.Machine && !admin {
			return ErrAdmin
		}
		if kind == "startup" {
			return setStartup(it, enabled)
		}
		return setMenu(it, enabled)
	}
	return errors.New("项目已变化，请刷新后重试")
}

func readText(root registry.Key, path, name string) string {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	value, _, _ := k.GetStringValue(name)
	return strings.TrimSpace(value)
}

const versionKey = "SOFTWARE\\Microsoft\\Windows\\CurrentVersion\\"
const approvedKey = versionKey + "Explorer\\StartupApproved\\"

func approval(old []byte, enabled bool, now time.Time) []byte {
	state := make([]byte, 12)
	state[0] = 2
	if len(old) == 12 {
		state[0] = old[0] &^ 1
	}
	if !enabled {
		state[0] |= 1
		binary.LittleEndian.PutUint64(state[4:], uint64(now.UnixNano()/100+116444736000000000))
	}
	return state
}

func setStartup(it item, enabled bool) error {
	k, _, err := registry.CreateKey(it.root, it.key, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	current, _, err := k.GetBinaryValue(it.value)
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	if !bytes.Equal(current, it.state) {
		return errors.New("启动项已被其他程序更改，请刷新后重试")
	}
	return k.SetBinaryValue(it.value, approval(it.state, enabled, time.Now()))
}

// StartupApproved stores a DWORD flag and a FILETIME. Keep unknown formats
// untouched so newer or managed entries stay under Windows control.
func knownApproval(state []byte) bool {
	if len(state) != 12 {
		return false
	}
	switch binary.LittleEndian.Uint32(state) {
	case 2, 3, 6, 7:
		return true
	}
	return false
}

func startupItems(machineOnly bool) []item {
	var all []item
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		machine := root == registry.LOCAL_MACHINE
		if machineOnly && !machine {
			continue
		}
		scope := "当前用户"
		folder := windows.FOLDERID_Startup
		if machine {
			scope = "所有用户"
			folder = windows.FOLDERID_CommonStartup
		}
		add := func(source, name, command string) {
			if name == "" || command == "" || strings.EqualFold(name, "SecurityHealth") {
				return
			}
			key := approvedKey + source
			var state []byte
			k, err := registry.OpenKey(root, key, registry.QUERY_VALUE)
			if err == nil {
				state, _, err = k.GetBinaryValue(name)
				k.Close()
			}
			if err != nil && !errors.Is(err, registry.ErrNotExist) {
				return
			}
			if err == nil && !knownApproval(state) {
				return
			}
			area := scope
			if source == "StartupFolder" {
				area += " · 启动文件夹"
			} else if source == "Run32" {
				area += " · 32 位"
			}
			all = append(all, item{Entry: Entry{Name: name, Detail: command, Scope: area, Enabled: len(state) == 0 || state[0]&1 == 0}, root: root, key: key, value: name, state: state})
		}
		for _, source := range []string{"Run", "Run32"} {
			view := uint32(registry.WOW64_64KEY)
			if source == "Run32" {
				if !machine {
					continue
				}
				view = registry.WOW64_32KEY
			}
			k, err := registry.OpenKey(root, versionKey+"Run", registry.QUERY_VALUE|view)
			if err != nil {
				continue
			}
			names, _ := k.ReadValueNames(-1)
			for _, name := range names {
				if cmd, _, err := k.GetStringValue(name); err == nil {
					add(source, name, strings.TrimSpace(cmd))
				}
			}
			k.Close()
		}
		if dir, err := windows.KnownFolderPath(folder, 0); err == nil {
			files, _ := os.ReadDir(dir)
			for _, f := range files {
				if !f.IsDir() && !strings.EqualFold(f.Name(), "desktop.ini") {
					add("StartupFolder", f.Name(), filepath.Join(dir, f.Name()))
				}
			}
		}
	}
	return all
}
