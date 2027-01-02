package management

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"winkit/internal/community"
	"winkit/internal/config"
)

func TestPopupGuards(t *testing.T) {
	const popup = 0x90000000
	if !safePopup(popup, "Promo", "每日推荐") {
		t.Fatal("popup rejected")
	}
	for _, tc := range []struct {
		style        uint32
		class, title string
	}{
		{0x10000000, "App", ""}, {popup | 0x40000, "App", ""}, {popup, "#32770", "Dialog"},
		{popup, "Promo", "登录验证"}, {popup, "Promo", "保存文件"}, {popup, "Promo", "Security warning"},
	} {
		if safePopup(tc.style, tc.class, tc.title) {
			t.Fatal(tc)
		}
	}
	r := config.PopupRule{Path: `C:\App.exe`, Class: "Promo", Title: "每日推荐", Width: 300, Height: 200}
	for _, field := range []string{"path", "title", "class", "width", "height"} {
		other := r
		switch field {
		case "path":
			other.Path = `D:\App.exe`
		case "title":
			other.Title = ""
		case "class":
			other.Class = "Other"
		case "width":
			other.Width++
		case "height":
			other.Height++
		}
		if SamePopup(r, other) {
			t.Fatal("unexpected match", field)
		}
	}
}

// Only the synthetic off-screen test window is ever targeted by this rule.
func TestPopupShowEvent(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const env = "WINKIT_POPUP_FIXTURE"
	if file := os.Getenv(env); file != "" {
		class, _ := windows.UTF16PtrFromString("STATIC")
		title, _ := windows.UTF16PtrFromString("WinKit Popup Fixture")
		x := int32(-32000)
		hwnd, _, err := popupUser.NewProc("CreateWindowExW").Call(0x08000080, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)), 0x90000000, uintptr(x), uintptr(x), 360, 200, 0, 0, 0, 0)
		if hwnd == 0 {
			t.Fatal(err)
		}
		defer popupUser.NewProc("DestroyWindow").Call(hwnd)
		if err := os.WriteFile(file, []byte(strconv.FormatUint(uint64(hwnd), 10)), 0600); err != nil {
			t.Fatal(err)
		}
		var msg [8]uintptr
		rc, _, _ := popupUser.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg[0])), hwnd, 0x10, 0x10)
		if rc != 1 || msg[0] != hwnd || uint32(msg[1]) != 0x10 {
			t.Fatal("no WM_CLOSE")
		}
		return
	}
	if windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("elevated windows deliberately excluded")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	defer ApplyPopups(config.Settings{}, nil)
	fixture := func() (*exec.Cmd, windows.HWND) {
		path := filepath.Join(t.TempDir(), "ready")
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPopupShowEvent$")
		cmd.Env = append(os.Environ(), env+"="+path)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if cmd.ProcessState == nil {
				_ = cmd.Wait()
			}
		})
		// Use the fixture's own handle: EnumWindows can temporarily omit
		// a new off-screen window while desktop composition is updating.
		for range 150 {
			if data, err := os.ReadFile(path); err == nil {
				if handle, err := strconv.ParseUint(string(data), 10, 64); err == nil {
					w := windows.HWND(handle)
					if candidate, pid := inspectPopup(w); pid == uint32(cmd.Process.Pid) && candidate.Title == "WinKit Popup Fixture" {
						return cmd, w
					}
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("no matching child window")
		return nil, 0
	}
	// Create the receiving thread's message queue before installing the
	// out-of-context WinEvent hook, as in the application's message loop.
	peek := popupUser.NewProc("PeekMessageW")
	var queue [8]uintptr
	peek.Call(uintptr(unsafe.Pointer(&queue[0])), 0, 0, 0, 0)
	first, w := fixture()
	rule := PopupCandidate(w)
	if rule.Path == "" {
		t.Fatal("missing executable")
	}
	rule.Enabled = true
	cfg := config.Settings{PopupEnabled: true, PopupRules: []config.PopupRule{rule}}
	if err := ApplyPopups(cfg, nil); err != nil {
		t.Fatal(err)
	}
	CheckPopup(w)
	cfg.PopupEnabled = false
	if err := ApplyPopups(cfg, nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(230 * time.Millisecond)
	if !windows.IsWindow(w) || monitor.hook != 0 {
		t.Fatal("pause did not cancel pending close")
	}
	cfg.PopupEnabled = true
	if err := ApplyPopups(cfg, nil); err != nil {
		t.Fatal(err)
	}
	CheckPopup(w)
	if err := first.Wait(); err != nil {
		t.Fatal("selected window", err)
	}
	next, w := fixture()
	if actual := PopupCandidate(w); !SamePopup(actual, rule) {
		t.Fatalf("fixture differs: %+v -> %+v", rule, actual)
	}
	// The handle can be reused by another process as soon as the fixture
	// exits. Verify the fixture received WM_CLOSE, not the lifetime of a number.
	done := make(chan error, 1)
	go func() { done <- next.Wait() }()
	tick := time.NewTicker(15 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal("recurring popup was not closed", err)
			}
			return
		case <-tick.C:
			var msg [8]uintptr
			peek.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0, 1)
		}
	}
}

func TestManualPopupOverridesCommunity(t *testing.T) {
	candidate := config.PopupRule{Path: "C:/minipage.exe", Title: "今日热点", Class: "Example", Width: 320, Height: 230}
	m := popupMonitor{community: community.Load(t.TempDir()).Rules}
	if !m.matches(candidate, 0) {
		t.Fatal("missed community match")
	}
	m.rules = []config.PopupRule{candidate}
	if m.matches(candidate, 0) {
		t.Fatal("disabled manual rule should exempt a popup")
	}
	m.rules[0].Enabled = true
	if !m.matches(candidate, 0) {
		t.Fatal("manual block ignored")
	}
	m.allow = []string{"c:/MINIPAGE.exe"}
	if m.matches(candidate, 0) {
		t.Fatal("manual rule bypassed allow list")
	}
	m.rules = nil
	if m.matches(candidate, 0) {
		t.Fatal("community rule bypassed allow list")
	}
	m.allow = nil
	m.community = nil
	if m.matches(candidate, 0) {
		t.Fatal("unexpected match while paused")
	}
}
