//go:build windows

package keymap

import (
	"testing"
	"unsafe"

	"winkit/internal/config"
)

func TestWin32StructLayouts(t *testing.T) {
	if got := unsafe.Sizeof(winInput{}); got != 40 {
		t.Fatalf("sizeof(winInput) = %d, want 40 on windows/amd64", got)
	}
	if got := unsafe.Sizeof(kbdLLHookStruct{}); got != 24 {
		t.Fatalf("sizeof(kbdLLHookStruct) = %d, want 24 on windows/amd64", got)
	}
	if got := unsafe.Offsetof(winInput{}.ki); got != 8 {
		t.Fatalf("offsetof(winInput.ki) = %d, want 8", got)
	}
}

func TestParseComboAndMatchPriority(t *testing.T) {
	mods, vk, err := ParseCombo("Ctrl+Alt+C")
	if err != nil {
		t.Fatalf("ParseCombo failed: %v", err)
	}
	if mods != (ModCtrl|ModAlt) || vk != uint32('C') {
		t.Fatalf("unexpected ParseCombo result: mods=%v vk=%x", mods, vk)
	}

	eng := NewEngine()
	eng.enabled = true
	eng.keyRules = []compiledKeyRule{
		{fromVK: VKCapsLock, toVK: VKEscape, targetApp: ""},
		{fromVK: VKCapsLock, toVK: VKLControl, targetApp: "code.exe"},
	}

	// Global fallback
	r, ok := eng.matchKey(VKCapsLock, func() string { return "notepad.exe" })
	if !ok || r.toVK != VKEscape {
		t.Fatalf("expected global CapsLock->Esc, got %+v (ok=%v)", r, ok)
	}
	// App-specific priority
	r, ok = eng.matchKey(VKCapsLock, func() string { return "code.exe" })
	if !ok || r.toVK != VKLControl {
		t.Fatalf("expected app-specific CapsLock->LCtrl, got %+v (ok=%v)", r, ok)
	}

	if err := ValidateKeyRemap(config.KeyRemap{FromKey: "A", ToKey: "A"}); err == nil {
		t.Fatal("expected error for identical FromKey and ToKey")
	}
}

func TestSystemActions(t *testing.T) {
	for _, key := range AllKeyOptions() {
		if key.SystemAction != (isMediaKey(key.VK) || key.Name == captureAction) {
			t.Fatalf("incorrect system action metadata for %s", key.Name)
		}
	}
	for action, vk := range map[string]uint32{
		"VolumeUp": VKVolumeUp, "VolumeDown": VKVolumeDown, "VolumeMute": VKVolumeMute,
		"MediaPlayPause": VKMediaPlay, "MediaPrev": VKMediaPrev, "MediaNext": VKMediaNext, "MediaStop": VKMediaStop,
	} {
		t.Run(action, func(t *testing.T) {
			single := config.KeyRemap{FromKey: "F8", ToKey: action, Enabled: true}
			combo := config.ShortcutRemap{FromCombo: "Ctrl+Up", ToCombo: action, TargetApp: "test.exe", Enabled: true}
			if err := ValidateKeyRemap(single); err != nil {
				t.Fatal(err)
			}
			if err := ValidateShortcutRemap(combo); err != nil {
				t.Fatal(err)
			}
			e := NewEngine()
			// Compile normally but capture the events instead of installing a real hook.
			if err := e.Apply(false, []config.KeyRemap{single}, []config.ShortcutRemap{combo}); err != nil {
				t.Fatal(err)
			}
			e.enabled = true
			e.sendCh = make(chan []winInput, 8)
			ctrl := func() ModMask { return ModCtrl }
			if e.remapKey(VKUp, true, ctrl, func() string { return "other.exe" }) {
				t.Fatal("shortcut applied outside its target app")
			}
			f8, _ := LookupVK("F8")
			for _, src := range []uint32{f8, VKUp} {
				mods := func() ModMask {
					if src == VKUp {
						return ModCtrl
					}
					return 0
				}
				for _, down := range []bool{true, true, false, true, false} {
					if !e.remapKey(src, down, mods, func() string { return "test.exe" }) {
						t.Fatal("source event leaked")
					}
				}
				want := 2
				if vk == VKVolumeUp || vk == VKVolumeDown {
					want = 3
				}
				if len(e.sendCh) != want {
					t.Fatalf("sent %d taps, want %d", len(e.sendCh), want)
				}
				for range want {
					batch := <-e.sendCh
					if len(batch) != 2 {
						t.Fatalf("unexpected modifier events: %+v", batch)
					}
					for i, event := range batch {
						flags := uint32(keyeventfExtKey)
						if i == 1 {
							flags |= keyeventfKeyUp
						}
						if event.ki.wVk != uint16(vk) || event.ki.dwFlags != flags || event.ki.dwExtraInfo != injectedTag {
							t.Fatalf("bad media event: %+v", event)
						}
					}
				}
			}
		})
	}
}

func TestCaptureRemap(t *testing.T) {
	eng := NewEngine()
	n := 0
	eng.OnCapture = func() { n++ }
	key := config.KeyRemap{FromKey: "F8", ToKey: captureAction, Enabled: true}
	combo := config.ShortcutRemap{FromCombo: "Ctrl+P", ToCombo: captureAction, Enabled: true}
	if ValidateKeyRemap(key) != nil || ValidateShortcutRemap(combo) != nil {
		t.Fatal("capture target rejected")
	}
	if _, ok := LookupVK(captureAction); ok {
		t.Fatal("action is not a physical source key")
	}
	if err := eng.Apply(false, []config.KeyRemap{key}, []config.ShortcutRemap{combo}); err != nil {
		t.Fatal(err)
	}
	eng.enabled = true
	for _, name := range []string{"F8", "P"} {
		vk, _ := LookupVK(name)
		for _, down := range []bool{true, true, false} {
			if !eng.remapKey(vk, down, func() ModMask { return ModCtrl }, func() string { return "" }) {
				t.Fatal("key leaked")
			}
		}
	}
	if n != 2 {
		t.Fatal(n)
	}
}
