package management

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Layout from restartmanager.h. The creation time distinguishes reused PIDs.
type rmProcess struct {
	PID                                uint32
	Created                            windows.Filetime
	Name                               [256]uint16
	Service                            [64]uint16
	Kind, Status, Session, Restartable uint32
}

type Owner struct {
	ID     string `json:"id"`
	PID    uint32 `json:"pid"`
	Name   string `json:"name"`
	Image  string `json:"image"`
	Reason string `json:"reason"`
}

var (
	rm            = windows.NewLazySystemDLL("rstrtmgr.dll")
	startSession  = rm.NewProc("RmStartSession")
	endSession    = rm.NewProc("RmEndSession")
	registerFiles = rm.NewProc("RmRegisterResources")
	listProcesses = rm.NewProc("RmGetList")
	postMessage   = windows.NewLazySystemDLL("user32.dll").NewProc("PostMessageW")
)

func resources(path string) ([]rmProcess, error) {
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var session uint32
	var key [33]uint16
	if rc, _, _ := startSession.Call(uintptr(unsafe.Pointer(&session)), 0, uintptr(unsafe.Pointer(&key[0]))); rc != 0 {
		return nil, syscall.Errno(rc)
	}
	defer endSession.Call(uintptr(session))
	if rc, _, _ := registerFiles.Call(uintptr(session), 1, uintptr(unsafe.Pointer(&file)), 0, 0, 0, 0); rc != 0 {
		return nil, syscall.Errno(rc)
	}
	var needed, count, reason uint32
	var list []rmProcess
	for range 5 {
		var buf *rmProcess
		if len(list) > 0 {
			buf = &list[0]
		}
		count = uint32(len(list))
		rc, _, _ := listProcesses.Call(uintptr(session), uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(buf)), uintptr(unsafe.Pointer(&reason)))
		if rc == 0 && count <= uint32(len(list)) {
			return list[:count], nil
		}
		if rc != uintptr(windows.ERROR_MORE_DATA) {
			return nil, syscall.Errno(rc)
		}
		if needed > 16384 {
			break
		}
		list = make([]rmProcess, needed)
	}
	return nil, errors.New("占用列表正在变化，请刷新重试")
}

type appWindows struct {
	pid     uint32
	handles []windows.HWND
}

var collectAppWindow = syscall.NewCallback(func(hwnd windows.HWND, out *appWindows) uintptr {
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err == nil && pid == out.pid && windows.IsWindowVisible(hwnd) {
		out.handles = append(out.handles, hwnd)
	}
	return 1
})

func processWindows(pid uint32) []windows.HWND {
	out := appWindows{pid: pid}
	_ = windows.EnumWindows(collectAppWindow, unsafe.Pointer(&out))
	return out.handles
}

func (p rmProcess) id() string {
	return fmt.Sprintf("%d-%08x%08x", p.PID, p.Created.HighDateTime, p.Created.LowDateTime)
}

func (p rmProcess) inspect() (Owner, windows.Handle) {
	o := Owner{ID: p.id(), PID: p.PID, Name: windows.UTF16ToString(p.Name[:]), Reason: "无法验证进程身份"}
	if o.Name == "" {
		o.Name = "进程 " + fmt.Sprint(p.PID)
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.PID)
	if err != nil {
		return o, 0
	}
	var created, exit, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &created, &exit, &kernel, &user) != nil || created != p.Created {
		return o, h
	}
	buf := make([]uint16, 32768)
	size := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &size) != nil {
		return o, h
	}
	o.Image = windows.UTF16ToString(buf[:size])
	var sid uint32
	// Restart Manager also classifies GUI programs with an attached console as RmConsole.
	const rmConsole = 5
	if p.PID == uint32(os.Getpid()) || (p.Kind >= 3 && p.Kind != rmConsole) || systemImage(o.Image) || p.Service[0] != 0 {
		o.Reason = "系统或受保护进程"
	} else if windows.ProcessIdToSessionId(uint32(os.Getpid()), &sid) != nil || sid != p.Session {
		o.Reason = "其他会话"
	} else if !sameUser(h) {
		o.Reason = "其他账户或受保护进程"
	} else if len(processWindows(p.PID)) == 0 {
		o.Reason = "无可关闭的窗口"
	} else {
		o.Reason = ""
	}
	return o, h
}

func sameUser(h windows.Handle) bool {
	var token windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false
	}
	other, err := token.GetTokenUser()
	return err == nil && me.User.Sid.Equals(other.User.Sid)
}

func localFile(path string) (string, error) {
	path = filepath.Clean(strings.Trim(strings.TrimSpace(path), `"`))
	if !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 || strings.Contains(path[2:], ":") {
		return "", errors.New("请选择本地文件或输入完整路径")
	}
	info, err := os.Stat(path)
	// An exclusive handle can prevent opening the file for attributes.
	if err != nil && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return "", err
	}
	if info != nil && !info.Mode().IsRegular() {
		return "", errors.New("请选择单个文件")
	}
	return path, nil
}

func Owners(path string) ([]Owner, error) {
	path, err := localFile(path)
	if err != nil {
		return nil, err
	}
	list, err := resources(path)
	if err != nil {
		return nil, err
	}
	result := make([]Owner, 0, len(list))
	for _, p := range list {
		o, h := p.inspect()
		if h != 0 {
			windows.CloseHandle(h)
		}
		result = append(result, o)
	}
	return result, nil
}

// Only request a normal close after confirming the same process still holds
// this file. Keep its handle open, then check each target window again.
func RequestClose(path, id string) error {
	path, err := localFile(path)
	if err != nil {
		return err
	}
	list, err := resources(path)
	if err != nil {
		return err
	}
	for _, p := range list {
		if p.id() != id {
			continue
		}
		o, h := p.inspect()
		if h != 0 {
			defer windows.CloseHandle(h)
		}
		if o.Reason != "" {
			return errors.New(o.Reason)
		}
		sent := false
		for _, w := range processWindows(p.PID) {
			var pid uint32
			if _, err := windows.GetWindowThreadProcessId(w, &pid); err == nil && pid == p.PID {
				if ok, _, _ := postMessage.Call(uintptr(w), 0x0010 /* WM_CLOSE */, 0, 0); ok != 0 {
					sent = true
				}
			}
		}
		if !sent {
			return errors.New("无法发送关闭请求，请在应用中手动关闭文件")
		}
		return nil
	}
	return errors.New("占用状态已变化，请刷新后重试")
}
