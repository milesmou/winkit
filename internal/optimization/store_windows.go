package optimization

import (
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The settings we manage are DWORDs, strings or absent (nil).
type store interface {
	read(path, name string) (any, error)
	write(path, name string, value any) error
	widgetsInstalled() (bool, error)
}

type machine struct{}

// Only allowlisted Explorer definitions carry the current-user prefix.
func splitRoot(path string) (registry.Key, string) {
	if key, ok := strings.CutPrefix(path, `HKCU\`); ok {
		return registry.CURRENT_USER, key
	}
	return registry.LOCAL_MACHINE, path
}

func (machine) read(path, name string) (any, error) {
	root, path := splitRoot(path)
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer k.Close()
	_, kind, err := k.GetValue(name, nil)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	switch kind {
	case registry.DWORD:
		n, _, err := k.GetIntegerValue(name)
		return uint32(n), err
	case registry.SZ:
		str, _, err := k.GetStringValue(name)
		return str, err
	default:
		return nil, registry.ErrUnexpectedType
	}
}

func (machine) write(path, name string, value any) error {
	const access = registry.SET_VALUE | registry.WOW64_64KEY
	root, path := splitRoot(path)
	k, err := registry.OpenKey(root, path, access)
	if errors.Is(err, registry.ErrNotExist) {
		if value == nil {
			return nil
		}
		k, _, err = registry.CreateKey(root, path, access)
	}
	if err != nil {
		return err
	}
	defer k.Close()
	switch v := value.(type) {
	case nil:
		err = k.DeleteValue(name)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	case uint32:
		return k.SetDWordValue(name, v)
	case string:
		return k.SetStringValue(name, v)
	default:
		return registry.ErrUnexpectedType
	}
}

func number(s store, path, name string, fallback uint32) (uint32, error) {
	v, err := s.read(path, name)
	if err != nil || v == nil {
		return fallback, err
	}
	n, ok := v.(uint32)
	if !ok {
		return 0, registry.ErrUnexpectedType
	}
	return n, nil
}

type edit struct {
	path, name string
	value      any
}

// Roll back our own changes on a partial failure, including originally absent values.
func apply(s store, edits ...edit) (err error) {
	// Save the first original in the same rollback transaction.
	if t, ok := s.(tracked); ok {
		op, e := t.backup()
		if e != nil {
			return e
		}
		if op.path != "" {
			edits = append([]edit{op}, edits...)
		}
	}
	var undo []edit
	defer func() {
		if err == nil {
			return
		}
		failed := false
		for i := len(undo) - 1; i >= 0; i-- {
			prev := undo[i]
			if e := s.write(prev.path, prev.name, prev.value); e != nil {
				failed = true
			}
		}
		if failed {
			err = fmt.Errorf("%w；部分设置未能还原，请刷新检查", err)
		}
	}()
	for _, op := range edits {
		before, e := s.read(op.path, op.name)
		if e != nil {
			return e
		}
		if before == op.value {
			continue
		}
		if e = s.write(op.path, op.name, op.value); e != nil {
			return e
		}
		undo = append(undo, edit{op.path, op.name, before})
		actual, e := s.read(op.path, op.name)
		if e != nil {
			return e
		}
		if actual != op.value {
			return fmt.Errorf("未能确认修改结果，请刷新并检查组织策略")
		}
	}
	return nil
}

var getPackagesByPackageFamily = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetPackagesByPackageFamily")

func (machine) widgetsInstalled() (bool, error) {
	return hasPackage("MicrosoftWindows.Client.WebExperience_cw5n1h2txyewy")
}

// The size query alone gives the package count for the current user.
func hasPackage(family string) (bool, error) {
	if err := getPackagesByPackageFamily.Find(); err != nil {
		return false, err
	}
	name, err := windows.UTF16PtrFromString(family)
	if err != nil {
		return false, err
	}
	var count, chars uint32
	code, _, _ := getPackagesByPackageFamily.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&count)), 0, uintptr(unsafe.Pointer(&chars)), 0)
	if code != 0 && code != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
		return false, windows.Errno(code)
	}
	return count > 0, nil
}
