package sysutil

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type shellExecuteInfoW struct {
	cbSize         uint32
	fMask          uint32
	hwnd           uintptr
	lpVerb         *uint16
	lpFile         *uint16
	lpParameters   *uint16
	lpDirectory    *uint16
	nShow          int32
	hInstApp       uintptr
	lpIDList       uintptr
	lpClass        *uint16
	hkeyClass      uintptr
	dwHotKey       uint32
	hIconOrMonitor uintptr
	hProcess       windows.Handle
}

var procShellExecuteEx = shell32.NewProc("ShellExecuteExW")

// StartElevated uses the normal Windows consent flow. The caller owns the process handle.
func StartElevated(file, params string, show int32) (windows.Handle, error) {
	target, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return 0, err
	}
	args, err := windows.UTF16PtrFromString(params)
	if err != nil {
		return 0, err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	const noCloseProcess = 0x40
	const noAsync = 0x100
	info := shellExecuteInfoW{
		cbSize: uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		fMask:  noCloseProcess | noAsync, lpVerb: verb, lpFile: target, lpParameters: args, nShow: show,
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err == nil || err == windows.Errno(1) {
		defer windows.CoUninitialize()
	}
	ok, _, err := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return 0, errors.New("已取消管理员授权")
		}
		return 0, fmt.Errorf("请求管理员权限失败：%w", err)
	}
	if info.hProcess == 0 {
		return 0, errors.New("未能获取管理员进程")
	}
	return info.hProcess, nil
}

const TaskFlag = "--winkit-task="
const pipePrefix = `\\.\pipe\WinKit.Task.`

func pipeName(id string) (*uint16, error) {
	return windows.UTF16PtrFromString(pipePrefix + id)
}

func taskListener(id string) (windows.Handle, error) {
	name, err := pipeName(id)
	if err != nil {
		return 0, err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return 0, err
	}
	// Permit an administrator signing in with another account at the UAC prompt.
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;BA)(A;;GA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return 0, err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	return windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_FIRST_PIPE_INSTANCE|windows.FILE_FLAG_OVERLAPPED, windows.PIPE_REJECT_REMOTE_CLIENTS, 1, 65536, 65536, 0, &sa)
}

func acceptTask(pipe, child windows.Handle) error {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	ov := windows.Overlapped{HEvent: event}
	switch err = windows.ConnectNamedPipe(pipe, &ov); err {
	case windows.ERROR_IO_PENDING:
		result, waitErr := windows.WaitForMultipleObjects([]windows.Handle{event, child}, false, 15000)
		var count uint32
		if waitErr != nil || result != windows.WAIT_OBJECT_0 {
			_ = windows.CancelIoEx(pipe, &ov)
			_ = windows.GetOverlappedResult(pipe, &ov, &count, true)
			return errors.New("管理员进程未能连接")
		}
		if err = windows.GetOverlappedResult(pipe, &ov, &count, true); err != nil {
			return err
		}
	case nil, windows.ERROR_PIPE_CONNECTED:
	default:
		return err
	}
	pid, err := windows.GetProcessId(child)
	if err != nil {
		return err
	}
	var client uint32
	if windows.GetNamedPipeClientProcessId(pipe, &client) != nil || client != pid {
		return errors.New("管理员进程身份不匹配")
	}
	return nil
}

// OpenTask raises only a fresh copy of this executable. No operation, user
// data or response file is passed through the command line.
func OpenTask() (*os.File, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	id := strconv.Itoa(os.Getpid()) + "-" + rand.Text()
	pipe, err := taskListener(id)
	if err != nil {
		return nil, err
	}
	child, err := StartElevated(exe, TaskFlag+id, windows.SW_HIDE)
	if err == nil {
		defer windows.CloseHandle(child)
		err = acceptTask(pipe, child)
	}
	if err != nil {
		windows.CloseHandle(pipe)
		return nil, err
	}
	return taskFile(pipe, 5*time.Minute)
}

func taskFile(h windows.Handle, timeout time.Duration) (*os.File, error) {
	f := os.NewFile(uintptr(h), "WinKit.Task")
	if err := f.SetDeadline(time.Now().Add(timeout)); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func taskID(id string) (uint32, error) {
	raw, nonce, ok := strings.Cut(id, "-")
	pid, err := strconv.ParseUint(raw, 10, 32)
	if !ok || err != nil || pid == 0 || len(nonce) != 26 || strings.Trim(nonce, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" {
		return 0, errors.New("无效的管理员任务编号")
	}
	return uint32(pid), nil
}

// Verify the pipe belongs to the requesting WinKit binary before reading
// any data. Limit the server's access to identification, never impersonation.
func ConnectTask(id string) (*os.File, error) {
	pid, err := taskID(id)
	if err != nil {
		return nil, err
	}
	parent, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(parent)
	buf := make([]uint16, 32768)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(parent, 0, &buf[0], &size); err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(filepath.Clean(exe), filepath.Clean(windows.UTF16ToString(buf[:size]))) {
		return nil, errors.New("任务来源无效")
	}
	name, err := pipeName(id)
	if err != nil {
		return nil, err
	}
	pipe, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
	if err != nil {
		return nil, err
	}
	var server uint32
	if windows.GetNamedPipeServerProcessId(pipe, &server) != nil || server != pid {
		windows.CloseHandle(pipe)
		return nil, errors.New("任务来源进程不匹配")
	}
	return taskFile(pipe, 15*time.Second)
}
