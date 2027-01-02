package optimization

import (
	"encoding/json"
	"errors"
	"time"

	"golang.org/x/sys/windows"
	"winkit/internal/sysutil"
)

// Store machine originals under HKLM. Elevated restore never consumes user
// files, registry paths, or raw values supplied by a client.
const machineBackup = preferences + `\OriginalsV1`
const userBackup = `HKCU\` + machineBackup

var invalidBackup = errors.New("原始设置备份无效，未更改系统")

type original struct {
	Number *uint32 `json:"n,omitempty"`
	Text   *string `json:"s,omitempty"`
}

func targets(id string) (string, []edit) {
	for _, d := range settings {
		if d.id != id || id == "smart" {
			continue
		}
		if id == "updates" {
			ops := []edit{{updateUX, pauseLimit, nil}, {preferences, savedLimit, nil}, {preferences, "PauseLimitExtended", nil}}
			for _, p := range pauseDates {
				ops = append(ops, edit{updateUX, p.start, nil}, edit{updateUX, p.end, nil})
			}
			return machineBackup, ops
		}
		ops := []edit{{d.path, d.name, nil}}
		if id == "uac" {
			ops = append(ops, edit{preferences, "PreviousAdminPrompt", nil})
		}
		return machineBackup, ops
	}
	for _, d := range explorerOptions {
		if id == d.id && d.path != shellIcons {
			return userBackup, []edit{{d.path, d.name, nil}}
		}
	}
	return "", nil
}

type tracked struct {
	desktop
	id string
}

func available(s store, path, id string) bool {
	value, err := s.read(path, id)
	_, ok := value.(string)
	return err == nil && ok
}

func (t tracked) backup() (edit, error) {
	path, ops := targets(t.id)
	if path == "" {
		return edit{}, nil
	}
	prev, err := t.read(path, t.id)
	if err != nil {
		return edit{}, err
	}
	if prev != nil {
		if _, err := decodeOriginal(prev, ops); err != nil {
			return edit{}, err
		}
		return edit{}, nil
	}
	vals := make([]original, len(ops))
	for i, op := range ops {
		if t.id == "autoHide" {
			hide, err := t.autoHide()
			if err != nil {
				return edit{}, err
			}
			n := uint32(0)
			if hide {
				n = 1
			}
			vals[i].Number = &n
			continue
		}
		v, err := t.read(op.path, op.name)
		if err != nil {
			return edit{}, err
		}
		switch x := v.(type) {
		case uint32:
			vals[i].Number = &x
		case string:
			vals[i].Text = &x
		case nil:
		default:
			return edit{}, invalidBackup
		}
	}
	data, err := json.Marshal(vals)
	return edit{path, t.id, string(data)}, err
}

func decodeOriginal(data any, ops []edit) ([]edit, error) {
	text, ok := data.(string)
	var vals []original
	if !ok || json.Unmarshal([]byte(text), &vals) != nil || len(vals) != len(ops) {
		return nil, invalidBackup
	}
	for i, v := range vals {
		if v.Number != nil && v.Text != nil {
			return nil, invalidBackup
		}
		if v.Number != nil {
			ops[i].value = *v.Number
		}
		if v.Text != nil {
			ops[i].value = *v.Text
		}
	}
	return ops, nil
}

func (t tracked) setAutoHide(enabled bool) error {
	op, err := t.backup()
	if err != nil {
		return err
	}
	if op.path != "" {
		if err = apply(t.desktop, op); err != nil {
			return err
		}
	}
	err = t.desktop.setAutoHide(enabled)
	if err != nil && op.path != "" {
		_ = t.write(op.path, op.name, nil)
	}
	return err
}

func restore(s desktop, id string, admin bool, build uint32) error {
	path, ops := targets(id)
	if path == "" {
		return errors.New("此设置不支持还原")
	}
	if path == machineBackup {
		if !admin {
			return ErrAdminRequired
		}
		for _, d := range settings {
			if d.id == id {
				item, _ := d.status(s, build, time.Now())
				if item.Mode != "on" && item.Mode != "off" {
					return errors.New("系统当前不允许更改此设置")
				}
			}
		}
	} else {
		for _, d := range explorerOptions {
			if d.id == id {
				o := d.read(s, build)
				if o.Disabled != "" || o.TaskbarSettings {
					return errors.New("系统当前不允许更改此设置")
				}
			}
		}
	}
	data, err := s.read(path, id)
	if err != nil {
		return err
	}
	if data == nil {
		return errors.New("未找到原始设置，请刷新重试")
	}
	ops, err = decodeOriginal(data, ops)
	if err != nil {
		return err
	}
	if id == "autoHide" {
		n, ok := ops[0].value.(uint32)
		if !ok || n > 1 {
			return invalidBackup
		}
		if err = s.setAutoHide(n == 1); err != nil {
			return err
		}
		ops = nil
	}
	return apply(s, append(ops, edit{path, id, nil})...)
}

func Restore(id string) error {
	mu.Lock()
	defer mu.Unlock()
	if err := restore(machine{}, id, sysutil.IsElevated(), windows.RtlGetVersion().BuildNumber); err != nil {
		return err
	}
	if path, _ := targets(id); path == userBackup {
		notifyExplorer()
	}
	return nil
}
