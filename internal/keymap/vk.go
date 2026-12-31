package keymap

import (
	"fmt"
	"strings"
)

// KeyOption represents a selectable key in the UI.
type KeyOption struct {
	Name         string `json:"name"`
	Label        string `json:"label"`
	VK           uint32 `json:"vk"`
	Group        string `json:"group"`
	SystemAction bool   `json:"systemAction,omitempty"`
}

// Modifier bitmask for shortcut rules.
type ModMask uint8

const (
	ModCtrl ModMask = 1 << iota
	ModAlt
	ModShift
	ModWin
)

// Common Windows Virtual-Key codes.
const (
	VKBackspace   uint32 = 0x08
	VKTab         uint32 = 0x09
	VKEnter       uint32 = 0x0D
	VKShift       uint32 = 0x10
	VKControl     uint32 = 0x11
	VKAlt         uint32 = 0x12
	VKPause       uint32 = 0x13
	VKCapsLock    uint32 = 0x14
	VKEscape      uint32 = 0x1B
	VKSpace       uint32 = 0x20
	VKPageUp      uint32 = 0x21
	VKPageDown    uint32 = 0x22
	VKEnd         uint32 = 0x23
	VKHome        uint32 = 0x24
	VKLeft        uint32 = 0x25
	VKUp          uint32 = 0x26
	VKRight       uint32 = 0x27
	VKDown        uint32 = 0x28
	VKPrintScreen uint32 = 0x2C
	VKInsert      uint32 = 0x2D
	VKDelete      uint32 = 0x2E
	VKLWin        uint32 = 0x5B
	VKRWin        uint32 = 0x5C
	VKApps        uint32 = 0x5D
	VKLShift      uint32 = 0xA0
	VKRShift      uint32 = 0xA1
	VKLControl    uint32 = 0xA2
	VKRControl    uint32 = 0xA3
	VKLAlt        uint32 = 0xA4
	VKRAlt        uint32 = 0xA5
	VKVolumeMute  uint32 = 0xAD
	VKVolumeDown  uint32 = 0xAE
	VKVolumeUp    uint32 = 0xAF
	VKMediaNext   uint32 = 0xB0
	VKMediaPrev   uint32 = 0xB1
	VKMediaStop   uint32 = 0xB2
	VKMediaPlay   uint32 = 0xB3
	VKOEM1        uint32 = 0xBA // ;:
	VKOEMPlus     uint32 = 0xBB // =+
	VKOEMComma    uint32 = 0xBC // ,<
	VKOEMMinus    uint32 = 0xBD // -_
	VKOEMPeriod   uint32 = 0xBE // .>
	VKOEM2        uint32 = 0xBF // /?
	VKOEM3        uint32 = 0xC0 // `~
	VKOEM4        uint32 = 0xDB // [{
	VKOEM5        uint32 = 0xDC // \|
	VKOEM6        uint32 = 0xDD // ]}
	VKOEM7        uint32 = 0xDE // '"
)

var (
	nameToVK   = map[string]uint32{}
	vkToName   = map[uint32]string{}
	allOptions []KeyOption
)

func init() {
	register := func(name, label, group string, vk uint32, aliases ...string) {
		allOptions = append(allOptions, KeyOption{Name: name, Label: label, VK: vk, Group: group, SystemAction: isMediaKey(vk)})
		nameToVK[strings.ToLower(name)] = vk
		if _, exists := vkToName[vk]; !exists {
			vkToName[vk] = name
		}
		for _, a := range aliases {
			nameToVK[strings.ToLower(a)] = vk
		}
	}

	// Special & Modifiers (most commonly remapped)
	register("CapsLock", "Caps Lock", "常用/修饰键", VKCapsLock, "caps", "capslk")
	register("Esc", "Escape (Esc)", "常用/修饰键", VKEscape, "escape")
	register("LCtrl", "Left Ctrl", "常用/修饰键", VKLControl, "leftctrl", "lcontrol", "ctrl", "control")
	register("RCtrl", "Right Ctrl", "常用/修饰键", VKRControl, "rightctrl", "rcontrol")
	register("LAlt", "Left Alt", "常用/修饰键", VKLAlt, "leftalt", "lmenu", "alt")
	register("RAlt", "Right Alt", "常用/修饰键", VKRAlt, "rightalt", "rmenu", "altgr")
	register("LShift", "Left Shift", "常用/修饰键", VKLShift, "leftshift", "shift")
	register("RShift", "Right Shift", "常用/修饰键", VKRShift, "rightshift")
	register("LWin", "Left Win", "常用/修饰键", VKLWin, "leftwin", "win", "meta", "super")
	register("RWin", "Right Win", "常用/修饰键", VKRWin, "rightwin")
	register("Apps", "Menu / Apps", "常用/修饰键", VKApps, "contextmenu", "menu")
	register("Tab", "Tab", "常用/修饰键", VKTab)
	register("Space", "Space (空格)", "常用/修饰键", VKSpace, " ")
	register("Enter", "Enter (回车)", "常用/修饰键", VKEnter, "return")
	register("Backspace", "Backspace (退格)", "常用/修饰键", VKBackspace, "bksp", "bs")
	register("Delete", "Delete", "常用/修饰键", VKDelete, "del")
	register("Insert", "Insert", "常用/修饰键", VKInsert, "ins")
	register("PrintScreen", "Print Screen", "常用/修饰键", VKPrintScreen, "prtsc", "snapshot")
	register("Pause", "Pause / Break", "常用/修饰键", VKPause)

	// Navigation
	register("Up", "Up (↑)", "方向/导航", VKUp, "arrowup")
	register("Down", "Down (↓)", "方向/导航", VKDown, "arrowdown")
	register("Left", "Left (←)", "方向/导航", VKLeft, "arrowleft")
	register("Right", "Right (→)", "方向/导航", VKRight, "arrowright")
	register("Home", "Home", "方向/导航", VKHome)
	register("End", "End", "方向/导航", VKEnd)
	register("PageUp", "Page Up", "方向/导航", VKPageUp, "pgup")
	register("PageDown", "Page Down", "方向/导航", VKPageDown, "pgdn")

	// Media
	register("VolumeUp", "音量加", "多媒体", VKVolumeUp)
	register("VolumeDown", "音量减", "多媒体", VKVolumeDown)
	register("VolumeMute", "静音切换", "多媒体", VKVolumeMute, "mute")
	register("MediaPlayPause", "播放/暂停", "多媒体", VKMediaPlay, "mediaplay")
	register("MediaPrev", "上一曲", "多媒体", VKMediaPrev, "mediaprevioustrack")
	register("MediaNext", "下一曲", "多媒体", VKMediaNext, "medianexttrack")
	register("MediaStop", "停止播放", "多媒体", VKMediaStop)

	// Function keys F1-F12
	for i := 1; i <= 12; i++ {
		n := fmt.Sprintf("F%d", i)
		register(n, n, "功能键", uint32(0x6F+i))
	}

	// Letters A-Z
	for c := 'A'; c <= 'Z'; c++ {
		n := string(c)
		register(n, n, "字母键", uint32(c))
	}

	// Digits 0-9
	for c := '0'; c <= '9'; c++ {
		n := string(c)
		register(n, n, "数字键", uint32(c))
	}

	// Punctuation
	register("`", "` (~)", "符号键", VKOEM3, "backquote", "tilde")
	register("-", "- (_)", "符号键", VKOEMMinus, "minus")
	register("=", "= (+)", "符号键", VKOEMPlus, "equal", "plus")
	register("[", "[ ({)", "符号键", VKOEM4, "bracketleft")
	register("]", "] (})", "符号键", VKOEM6, "bracketright")
	register(`\`, `\ (|)`, "符号键", VKOEM5, "backslash")
	register(";", "; (:)", "符号键", VKOEM1, "semicolon")
	register("'", "' (\")", "符号键", VKOEM7, "quote")
	register(",", ", (<)", "符号键", VKOEMComma, "comma")
	register(".", ". (>)", "符号键", VKOEMPeriod, "period")
	register("/", "/ (?)", "符号键", VKOEM2, "slash")
}

const captureAction = "ScreenCapture"

// AllKeyOptions returns the list of supported keys for UI pickers.
func AllKeyOptions() []KeyOption {
	cp := make([]KeyOption, len(allOptions))
	copy(cp, allOptions)
	return append(cp, KeyOption{Name: captureAction, Label: "截图与录屏", Group: "WinKit", SystemAction: true})
}

// LookupVK resolves a key name to its Windows Virtual-Key code.
func LookupVK(name string) (uint32, bool) {
	vk, ok := nameToVK[strings.ToLower(strings.TrimSpace(name))]
	return vk, ok
}

func isMediaKey(vk uint32) bool {
	return vk >= VKVolumeMute && vk <= VKMediaPlay
}

// IsExtendedVK returns true for keys requiring KEYEVENTF_EXTENDEDKEY in SendInput.
func IsExtendedVK(vk uint32) bool {
	switch vk {
	case VKInsert, VKDelete, VKHome, VKEnd, VKPageUp, VKPageDown,
		VKUp, VKDown, VKLeft, VKRight,
		VKRControl, VKRAlt, VKLWin, VKRWin, VKApps, VKPrintScreen:
		return true
	}
	return isMediaKey(vk)
}

// ParseCombo parses a shortcut string such as "Ctrl+Alt+C" or "Win+Shift+S".
func ParseCombo(combo string) (ModMask, uint32, error) {
	parts := strings.Split(combo, "+")
	var mods ModMask
	var trigger uint32
	for _, raw := range parts {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		switch strings.ToLower(p) {
		case "ctrl", "control", "lctrl", "rctrl":
			mods |= ModCtrl
		case "alt", "option", "lalt", "ralt":
			mods |= ModAlt
		case "shift", "lshift", "rshift":
			mods |= ModShift
		case "win", "meta", "super", "cmd", "lwin", "rwin":
			mods |= ModWin
		default:
			if trigger != 0 {
				return 0, 0, fmt.Errorf("组合键包含多个主键: %q", combo)
			}
			vk, ok := LookupVK(p)
			if !ok {
				return 0, 0, fmt.Errorf("未知按键: %q", p)
			}
			trigger = vk
		}
	}
	if trigger == 0 {
		return 0, 0, fmt.Errorf("组合键缺少主键: %q", combo)
	}
	return mods, trigger, nil
}
