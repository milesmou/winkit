//go:build windows

package keymap

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	procSetWindowsHookExW   = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procPeekMessageW        = user32.NewProc("PeekMessageW")
	procPostThreadMessageW  = user32.NewProc("PostThreadMessageW")
	procSendInput           = user32.NewProc("SendInput")
	procGetAsyncKeyState    = user32.NewProc("GetAsyncKeyState")
	procMapVirtualKeyW      = user32.NewProc("MapVirtualKeyW")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadPID  = user32.NewProc("GetWindowThreadProcessId")
)

const (
	whKeyboardLL    = 13
	wmKeyDown       = 0x0100
	wmKeyUp         = 0x0101
	wmSysKeyDown    = 0x0104
	wmSysKeyUp      = 0x0105
	wmQuit          = 0x0012
	llkhfInjected   = 0x10
	inputKeyboard   = 1
	keyeventfExtKey = 0x0001
	keyeventfKeyUp  = 0x0002
	mapvkVKToVSC    = 0
	injectedTag     = uintptr(0x574B4D50) // "WKMP"
	vkDummySuppress = uint32(0xE8)        // Unassigned VK used to suppress Start/Alt menu activation
)

type kbdLLHookStruct struct {
	vkCode      uint32
	scanCode    uint32
	flags       uint32
	time        uint32
	dwExtraInfo uintptr
}

// winInput matches Win32 INPUT on windows/amd64 (total size = 40 bytes).
type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	_           uint32
	dwExtraInfo uintptr
	_           [8]byte
}

type winInput struct {
	inputType uint32
	_         uint32
	ki        keybdInput
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	_       uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
	_       uint32
}

var (
	activeEngine atomic.Pointer[Engine]
	hookCB       = syscall.NewCallback(llKeyboardProc)
)

func (e *Engine) startHook() error {
	e.hookMu.Lock()
	defer e.hookMu.Unlock()
	if e.hookRunning {
		return nil
	}

	activeEngine.Store(e)
	sendCh := make(chan []winInput, 64)
	e.sendCh = sendCh
	e.hookDone = make(chan struct{})

	// Async SendInput worker so WH_KEYBOARD_LL callback never blocks.
	go func() {
		for batch := range sendCh {
			if len(batch) > 0 {
				procSendInput.Call(
					uintptr(len(batch)),
					uintptr(unsafe.Pointer(&batch[0])),
					unsafe.Sizeof(winInput{}),
				)
			}
		}
	}()

	ready := make(chan error, 1)
	tidCh := make(chan uint32, 1)

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(e.hookDone)

		tid := windows.GetCurrentThreadId()
		tidCh <- tid

		hHook, _, callErr := procSetWindowsHookExW.Call(
			whKeyboardLL,
			hookCB,
			0,
			0,
		)
		if hHook == 0 {
			ready <- fmt.Errorf("注册全局键盘钩子失败: %v", callErr)
			return
		}
		var msg winMsg
		// Ensure WM_QUIT can be posted even if disabled immediately after registration.
		procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 0)
		ready <- nil
		for {
			ret, _, _ := procGetMessageW.Call(
				uintptr(unsafe.Pointer(&msg)),
				0,
				0,
				0,
			)
			if int32(ret) <= 0 {
				break
			}
		}

		procUnhookWindowsHookEx.Call(hHook)
	}()

	tid := <-tidCh
	if err := <-ready; err != nil {
		activeEngine.CompareAndSwap(e, nil)
		close(sendCh)
		e.sendCh = nil
		<-e.hookDone
		return err
	}

	e.hookThreadID = tid
	e.hookRunning = true
	return nil
}

func (e *Engine) stopHook() {
	e.hookMu.Lock()
	defer e.hookMu.Unlock()
	if !e.hookRunning {
		return
	}
	tid := e.hookThreadID
	done := e.hookDone
	sendCh := e.sendCh
	e.hookRunning = false
	e.hookThreadID = 0
	if tid != 0 {
		procPostThreadMessageW.Call(uintptr(tid), wmQuit, 0, 0)
	}
	if done != nil {
		<-done
	}
	e.sendCh = nil
	activeEngine.CompareAndSwap(e, nil)
	if sendCh != nil {
		close(sendCh)
	}
	e.swallowUp = make(map[uint32]bool)
}

func (e *Engine) enqueueInputs(inputs []winInput) {
	if len(inputs) == 0 {
		return
	}
	if ch := e.sendCh; ch != nil {
		select {
		case ch <- inputs:
		default:
		}
	}
}

func llKeyboardProc(nCode int32, wParam uintptr, lParam uintptr) uintptr {
	if nCode < 0 {
		ret, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
		return ret
	}

	e := activeEngine.Load()
	if e == nil {
		ret, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
		return ret
	}

	kb := (*kbdLLHookStruct)(*(*unsafe.Pointer)(unsafe.Pointer(&lParam)))
	// Ignore our own injected keystrokes to prevent recursion.
	if (kb.flags&llkhfInjected) != 0 && kb.dwExtraInfo == injectedTag {
		ret, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
		return ret
	}

	isDown := wParam == wmKeyDown || wParam == wmSysKeyDown
	isUp := wParam == wmKeyUp || wParam == wmSysKeyUp
	if !isDown && !isUp {
		ret, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
		return ret
	}

	if e.remapKey(kb.vkCode, isDown, currentPhysicalMods, foregroundExeName) {
		return 1
	}
	ret, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
	return ret
}

// remapKey runs on the hook thread and reports whether to consume the event.
func (e *Engine) remapKey(vk uint32, isDown bool, modifiers func() ModMask, foreground func() string) bool {
	// Shortcuts and media actions already sent a complete down/up pair.
	if !isDown && e.swallowUp[vk] {
		delete(e.swallowUp, vk)
		return true
	}

	// 1. Check Shortcut Remaps on KeyDown (for non-modifier trigger keys).
	if isDown && !isModifierVK(vk) {
		mods := modifiers()
		if rule, ok := e.matchShortcut(mods, vk, foreground); ok {
			if rule.toVK == 0 {
				return e.captureKey(vk, true)
			}
			if rule.toMods == 0 && isMediaKey(rule.toVK) {
				e.sendMediaAction(vk, rule.toVK)
				return true
			}
			e.swallowUp[vk] = true
			e.enqueueInputs(buildShortcutBatch(mods, rule.toMods, rule.toVK))
			return true
		}
	}

	// 2. Check Single-Key Remaps on both KeyDown and KeyUp.
	if rule, ok := e.matchKey(vk, foreground); ok {
		if rule.toVK == 0 {
			return e.captureKey(vk, isDown)
		}
		if isMediaKey(rule.toVK) {
			if isDown {
				e.sendMediaAction(vk, rule.toVK)
			}
			return true
		}
		e.enqueueInputs([]winInput{makeKeyInput(rule.toVK, !isDown)})
		return true
	}

	return false
}

func (e *Engine) captureKey(vk uint32, down bool) bool {
	if e.OnCapture == nil {
		return false
	}
	if down && !e.swallowUp[vk] {
		e.swallowUp[vk] = true
		e.OnCapture()
	}
	return true
}

// Send a media key tap without releasing the user's held modifiers. This
// keeps a volume shortcut matched across repeats and subsequent presses.
func (e *Engine) sendMediaAction(source, target uint32) {
	if e.swallowUp[source] && target != VKVolumeUp && target != VKVolumeDown {
		return // Holding mute or play/pause should only toggle it once.
	}
	e.swallowUp[source] = true
	e.enqueueInputs([]winInput{makeKeyInput(target, false), makeKeyInput(target, true)})
}

func makeKeyInput(vk uint32, keyUp bool) winInput {
	sc, _, _ := procMapVirtualKeyW.Call(uintptr(vk), mapvkVKToVSC)
	var flags uint32
	if IsExtendedVK(vk) {
		flags |= keyeventfExtKey
	}
	if keyUp {
		flags |= keyeventfKeyUp
	}
	return winInput{
		inputType: inputKeyboard,
		ki: keybdInput{
			wVk:         uint16(vk),
			wScan:       uint16(sc),
			dwFlags:     flags,
			dwExtraInfo: injectedTag,
		},
	}
}

func buildShortcutBatch(physMods, targetMods ModMask, targetVK uint32) []winInput {
	var batch []winInput

	// Suppress unintended Start menu / Alt menu bar activation when releasing Win/Alt.
	if (physMods&(ModAlt|ModWin)) != 0 && (targetMods&(ModAlt|ModWin)) == 0 {
		batch = append(batch, makeKeyInput(vkDummySuppress, false), makeKeyInput(vkDummySuppress, true))
	}

	// Release physical modifiers not needed by target.
	releaseMod := func(m ModMask, leftVK, rightVK uint32) {
		if (physMods&m) != 0 && (targetMods&m) == 0 {
			if isKeyDown(leftVK) {
				batch = append(batch, makeKeyInput(leftVK, true))
			}
			if isKeyDown(rightVK) {
				batch = append(batch, makeKeyInput(rightVK, true))
			}
		}
	}
	releaseMod(ModCtrl, VKLControl, VKRControl)
	releaseMod(ModAlt, VKLAlt, VKRAlt)
	releaseMod(ModShift, VKLShift, VKRShift)
	releaseMod(ModWin, VKLWin, VKRWin)

	// Press target modifiers not already held.
	pressMod := func(m ModMask, vk uint32) bool {
		if (targetMods&m) != 0 && (physMods&m) == 0 {
			batch = append(batch, makeKeyInput(vk, false))
			return true
		}
		return false
	}
	pCtrl := pressMod(ModCtrl, VKLControl)
	pAlt := pressMod(ModAlt, VKLAlt)
	pShift := pressMod(ModShift, VKLShift)
	pWin := pressMod(ModWin, VKLWin)

	// Press and release target key.
	batch = append(batch, makeKeyInput(targetVK, false), makeKeyInput(targetVK, true))

	// Release modifiers we pressed.
	if pWin {
		batch = append(batch, makeKeyInput(VKLWin, true))
	}
	if pShift {
		batch = append(batch, makeKeyInput(VKLShift, true))
	}
	if pAlt {
		batch = append(batch, makeKeyInput(VKLAlt, true))
	}
	if pCtrl {
		batch = append(batch, makeKeyInput(VKLControl, true))
	}

	return batch
}

func isKeyDown(vk uint32) bool {
	ret, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	return (ret & 0x8000) != 0
}

func isModifierVK(vk uint32) bool {
	switch vk {
	case VKControl, VKLControl, VKRControl,
		VKAlt, VKLAlt, VKRAlt,
		VKShift, VKLShift, VKRShift,
		VKLWin, VKRWin:
		return true
	}
	return false
}

func currentPhysicalMods() ModMask {
	var m ModMask
	if isKeyDown(VKLControl) || isKeyDown(VKRControl) || isKeyDown(VKControl) {
		m |= ModCtrl
	}
	if isKeyDown(VKLAlt) || isKeyDown(VKRAlt) || isKeyDown(VKAlt) {
		m |= ModAlt
	}
	if isKeyDown(VKLShift) || isKeyDown(VKRShift) || isKeyDown(VKShift) {
		m |= ModShift
	}
	if isKeyDown(VKLWin) || isKeyDown(VKRWin) {
		m |= ModWin
	}
	return m
}

func foregroundExeName() string {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return ""
	}
	var pid uint32
	procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return ""
	}
	hProc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(hProc)

	buf := make([]uint16, 512)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(hProc, 0, &buf[0], &size); err != nil {
		return ""
	}
	fullPath := windows.UTF16ToString(buf[:size])
	return strings.ToLower(filepath.Base(fullPath))
}
