//go:build windows

// Package optimization exposes only the local Windows settings shown by WinKit.
package optimization

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/sys/windows"

	"winkit/internal/sysutil"
)

type Setting struct {
	CanRestore    bool   `json:"canRestore,omitempty"`
	ID            string `json:"id"`
	Mode          string `json:"mode"`
	Detail        string `json:"detail,omitempty"`
	PolicyBlocked bool   `json:"policyBlocked,omitempty"`
}

type State struct {
	IsAdmin bool      `json:"isAdmin"`
	Items   []Setting `json:"items"`
}

const (
	policySystem  = `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`
	widgetPolicy  = `SOFTWARE\Policies\Microsoft\Dsh`
	preferences   = `SOFTWARE\WinKit\Optimization`
	defaultPrompt = uint32(5)
)

type definition struct {
	id, path, name     string
	minBuild, fallback uint32
}

// The client supplies an ID and a boolean, never a registry path or raw value.
var settings = []definition{
	{id: "highlights", path: `SOFTWARE\Policies\Microsoft\Windows\Windows Search`, name: "EnableDynamicContentInWSB", minBuild: 19042, fallback: 1},
	{id: "widgets", path: widgetPolicy, name: "AllowNewsAndInterests", minBuild: 22000, fallback: 1},
	{id: "ceip", path: `SOFTWARE\Policies\Microsoft\SQMClient\Windows`, name: "CEIPEnable"},
	{id: "updates"},
	{id: "smart", path: `SYSTEM\CurrentControlSet\Control\CI\Policy`, name: "VerifiedAndReputablePolicyState", minBuild: 22621},
	{id: "uac", path: policySystem, name: "ConsentPromptBehaviorAdmin", fallback: defaultPrompt},
}

func (d definition) status(s store, build uint32, now time.Time) (Setting, uint32) {
	item := Setting{ID: d.id, Mode: "unknown", Detail: "无法读取当前设置，请检查系统权限。"}
	if build < d.minBuild {
		return Setting{ID: d.id, Mode: "unsupported"}, 0
	}
	if d.id == "updates" {
		return updateStatus(s, now), 0
	}
	if d.id == "uac" {
		// EnableLUA is a prerequisite, never a write target.
		master, err := number(s, policySystem, "EnableLUA", 1)
		if err != nil || master > 1 {
			return item, 0
		}
		if master == 0 {
			return Setting{ID: d.id, Mode: "unavailable", Detail: "系统已禁用 UAC，无法单独调整提权弹窗。"}, 0
		}
	}
	raw, err := s.read(d.path, d.name)
	if err == nil && raw == nil && d.id == "ceip" {
		raw, err = s.read(`SOFTWARE\Microsoft\SQMClient\Windows`, d.name)
	}
	if err != nil {
		return item, 0
	}
	if raw == nil && d.id != "smart" {
		raw = d.fallback
	}
	value, ok := raw.(uint32)
	if !ok {
		return item, 0
	}
	if d.id == "widgets" {
		installed, err := s.widgetsInstalled()
		if err != nil {
			item.Detail = "无法确认 Windows Web 体验包的安装状态，请刷新重试。"
			return item, 0
		}
		if !installed {
			detail := "需要安装 Windows Web 体验包，安装后请刷新。"
			if value == 0 {
				detail = "缺少 Windows Web 体验包，且小组件已被策略禁用。"
			}
			return Setting{ID: d.id, Mode: "missing", Detail: detail, PolicyBlocked: value == 0}, 0
		}
		// The local NewsAndInterests.admx maps enabled "Disable Widgets Board" to DWORD 0.
		board, err := number(s, widgetPolicy, "DisableWidgetsBoard", 1)
		if err != nil {
			return item, 0
		}
		if board == 0 {
			return widgetRestriction(), 0
		}
	}
	item.Detail = ""
	switch {
	case d.id == "smart" && value == 2:
		item.Mode = "evaluation"
	case value == 0:
		item.Mode = "off"
	case value == 1 || (d.id == "uac" && value <= 5):
		item.Mode = "on"
	default:
		item.Detail = "当前值不在支持的范围内。"
	}
	return item, value
}

func widgetRestriction() Setting {
	return Setting{ID: "widgets", Mode: "restricted", Detail: "请在“计算机配置 → 管理模板 → Windows 组件 → 小组件”中检查“允许小组件”和“禁用小组件板”。"}
}

func snapshot(s store, build uint32, admin bool, now time.Time) State {
	state := State{IsAdmin: admin}
	for _, d := range settings {
		item, _ := d.status(s, build, now)
		item.CanRestore = available(s, machineBackup, d.id)
		state.Items = append(state.Items, item)
	}
	return state
}

var mu sync.Mutex

func Read() State {
	mu.Lock()
	defer mu.Unlock()
	return snapshot(machine{}, windows.RtlGetVersion().BuildNumber, sysutil.IsElevated(), time.Now())
}

var ErrAdminRequired = errors.New("该操作需要管理员授权")

func Change(id string, enabled bool) (State, error) {
	mu.Lock()
	defer mu.Unlock()
	return change(tracked{machine{}, id}, windows.RtlGetVersion().BuildNumber, sysutil.IsElevated(), id, enabled, time.Now())
}

func change(s store, build uint32, admin bool, id string, enabled bool, now time.Time) (State, error) {
	for _, d := range settings {
		if d.id != id {
			continue
		}
		if id == "smart" {
			return State{}, fmt.Errorf("请在 Windows 安全中心更改智能应用控制")
		}
		current, value := d.status(s, build, now)
		if current.Mode != "on" && current.Mode != "off" {
			if current.Detail != "" {
				return State{}, errors.New(current.Detail)
			}
			return State{}, fmt.Errorf("当前系统无法修改此设置")
		}
		if (current.Mode == "on") != enabled {
			if !admin {
				return State{}, ErrAdminRequired
			}
			var err error
			switch id {
			case "updates":
				err = setUpdates(s, enabled, now)
			case "uac":
				err = d.setPrompt(s, enabled, value)
			default:
				target := uint32(0)
				if enabled {
					target = 1
				}
				err = apply(s, edit{d.path, d.name, target})
			}
			if id == "widgets" && errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				return State{}, fmt.Errorf("Windows 拒绝修改小组件策略，请检查本地组策略")
			}
			if err != nil {
				return State{}, fmt.Errorf("设置未能保存：%w", err)
			}
		}
		return snapshot(s, build, admin, now), nil
	}
	return State{}, fmt.Errorf("未知的优化设置")
}

func (d definition) setPrompt(s store, enabled bool, previous uint32) error {
	const saved = "PreviousAdminPrompt"
	if !enabled {
		return apply(s, edit{preferences, saved, previous}, edit{d.path, d.name, uint32(0)})
	}
	level, err := number(s, preferences, saved, defaultPrompt)
	if err != nil {
		return err
	}
	if level < 1 || level > 5 {
		level = defaultPrompt
	}
	return apply(s, edit{d.path, d.name, level}, edit{preferences, saved, nil})
}
