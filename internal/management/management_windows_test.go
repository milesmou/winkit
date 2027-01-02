package management

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func TestInventory(t *testing.T) {
	for _, kind := range []string{"menu", "startup"} {
		entries, err := List(kind)
		if err != nil {
			t.Fatal(err)
		}
		machines, err := items(kind, true)
		if err != nil {
			t.Fatal(err)
		}
		ids := map[string]bool{}
		for _, e := range entries {
			if ids[e.ID] || e.Name == "" || len(e.ID) != 64 {
				t.Fatal("invalid item", kind)
			}
			ids[e.ID] = true
		}
		for _, m := range machines {
			if !m.Machine || !ids[m.ID] {
				t.Fatal("invalid machine scope", kind)
			}
		}
		if Set(kind, strings.Repeat("0", 64), true, true, true) == nil {
			t.Fatal("accepted stale selection")
		}
		t.Log(kind, len(entries), "items,", len(machines), "machine")
	}
}

func TestMenuRoundTrip(t *testing.T) {
	it := item{root: registry.CURRENT_USER, key: `Software\WinKitTest-` + rand.Text(), value: "LegacyDisable"}
	k, _, err := registry.CreateKey(it.root, it.key, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	defer registry.DeleteKey(it.root, it.key)
	defer k.Close()
	for _, enabled := range []bool{false, true} {
		if err := setMenu(it, enabled); err != nil {
			t.Fatal(err)
		}
		if got, ok := menuState(it.root, it.key, it.value); !ok || got != enabled {
			t.Fatal(got, ok)
		}
	}
	if err := k.SetStringValue(it.value, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := menuState(it.root, it.key, it.value); ok || setMenu(it, true) == nil {
		t.Fatal("external restriction editable")
	}
}

func TestStartupRoundTrip(t *testing.T) {
	it := item{root: registry.CURRENT_USER, key: `Software\WinKitTest-` + rand.Text(), value: "Fixture"}
	defer registry.DeleteKey(it.root, it.key)
	if err := setStartup(it, false); err != nil {
		t.Fatal(err)
	}
	if setStartup(it, true) == nil {
		t.Fatal("stale write allowed")
	}
	k, err := registry.OpenKey(it.root, it.key, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	it.state, _, err = k.GetBinaryValue(it.value)
	if err != nil || !knownApproval(it.state) || it.state[0] != 3 {
		t.Fatal("not disabled")
	}
	if err := setStartup(it, true); err != nil {
		t.Fatal(err)
	}
	state, _, err := k.GetBinaryValue(it.value)
	if err != nil || !knownApproval(state) || state[0] != 2 {
		t.Fatal("not enabled")
	}
	if knownApproval(nil) || knownApproval(make([]byte, 12)) {
		t.Fatal("unknown approval accepted")
	}
}

func TestApproval(t *testing.T) {
	for _, flag := range []byte{2, 6} {
		data := make([]byte, 12)
		data[0] = flag
		now := time.Now()
		off := approval(data, false, now)
		if off[0] != flag+1 || binary.LittleEndian.Uint64(off[4:]) == 0 || !bytes.Equal(approval(off, true, now), data) {
			t.Fatal("unexpected approval roundtrip")
		}
	}
}

func TestFileOwners(t *testing.T) {
	if unsafe.Sizeof(rmProcess{}) != 668 {
		t.Fatal(unsafe.Sizeof(rmProcess{}))
	}
	dir := t.TempDir()
	if _, err := Owners(dir); err == nil {
		t.Fatal("directory accepted")
	}
	path := filepath.Join(dir, "临时 文件.txt")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	check := func(want bool) {
		owners, err := Owners(path)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, o := range owners {
			if o.PID == uint32(os.Getpid()) {
				found = true
				if o.Reason == "" || RequestClose(path, o.ID) == nil {
					t.Fatal("allowed closing self")
				}
			}
		}
		if found != want {
			t.Errorf("found self %t, want %t", found, want)
		}
	}
	check(true)
	f.Close()
	check(false)
}

// A dedicated test child holds only our temporary file. Its off-screen tool
// window acknowledges WM_CLOSE, without interacting with any user application.
func TestCooperativeClose(t *testing.T) {
	const childPath = "WINKIT_TEST_LOCK"
	if path := os.Getenv(childPath); path != "" {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		user := windows.NewLazySystemDLL("user32.dll")
		class, _ := windows.UTF16PtrFromString("STATIC")
		x := int32(-32000)
		hwnd, _, err := user.NewProc("CreateWindowExW").Call(0x08000080, uintptr(unsafe.Pointer(class)), 0, 0x90000000, uintptr(x), uintptr(x), 1, 1, 0, 0, 0, 0)
		if hwnd == 0 {
			t.Fatal(err)
		}
		defer user.NewProc("DestroyWindow").Call(hwnd)
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		var msg [8]uintptr
		rc, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg[0])), hwnd, 0x10, 0x10)
		if rc != 1 || msg[0] != hwnd || uint32(msg[1]) != 0x10 {
			t.Fatal("expected WM_CLOSE")
		}
		return
	}
	path := filepath.Join(t.TempDir(), "test.txt")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCooperativeClose$")
	cmd.Env = append(os.Environ(), childPath+"="+path)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		if cmd.ProcessState == nil {
			_ = cmd.Wait()
		}
	}()
	for range 50 {
		if _, err := os.Stat(path); err == nil {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	owners, err := Owners(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range owners {
		if int(o.PID) != cmd.Process.Pid {
			continue
		}
		if o.Reason != "" {
			t.Fatalf("unexpected child restriction %s", o.Reason)
		}
		if RequestClose(path, o.ID+"-stale") == nil {
			t.Fatal("accepted stale process")
		}
		if err := RequestClose(path, o.ID); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
		if RequestClose(path, o.ID) == nil {
			t.Fatal("accepted exited process")
		}
		return
	}
	t.Fatal("test child not found")
}
