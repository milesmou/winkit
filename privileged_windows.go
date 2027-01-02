package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"winkit/internal/management"
	"winkit/internal/optimization"
	"winkit/internal/sysutil"
	"winkit/internal/uninstaller"
)

// Each consent covers just one validated operation. No generic registry or
// command execution is exposed by the helper or bound to the WebView.
type adminTask struct {
	Action  string
	ID      string
	Enabled bool
	Cleanup uninstaller.CleanRequest
}
type adminReply struct {
	Result uninstaller.CleanResult
	Error  string
}

const maxTaskBytes = 1 << 20

var taskLock sync.Mutex

func (t adminTask) valid() bool {
	switch t.Action {
	case "setting", "restoreSetting":
		switch t.ID {
		case "highlights", "widgets", "ceip", "updates", "uac":
			return len(t.Cleanup.Items) == 0
		}
	case "menu", "startup":
		_, err := hex.DecodeString(t.ID)
		return len(t.ID) == 64 && err == nil && len(t.Cleanup.Items) == 0
	case "restoreIcon":
		return !t.Enabled && (t.ID == "arrow" || t.ID == "shield") && len(t.Cleanup.Items) == 0
	case "cleanup":
		return t.ID == "" && !t.Enabled && uninstaller.ValidMachineCleanup(t.Cleanup)
	}
	return false
}

func runAdminTask(task adminTask) (uninstaller.CleanResult, error) {
	var reply adminReply
	if !task.valid() {
		return reply.Result, errors.New("不支持的管理员操作")
	}
	data, err := json.Marshal(task)
	if err != nil || len(data) > maxTaskBytes {
		return reply.Result, errors.New("任务过大，请分批处理")
	}
	if !taskLock.TryLock() {
		return reply.Result, errors.New("另一项操作正在等待管理员授权或执行，请稍后重试")
	}
	defer taskLock.Unlock()
	conn, err := sysutil.OpenTask()
	if err != nil {
		return reply.Result, err
	}
	defer conn.Close()
	if _, err = conn.Write(data); err != nil {
		return reply.Result, errors.New("无法发送管理员任务")
	}
	if err = json.NewDecoder(io.LimitReader(conn, maxTaskBytes*2)).Decode(&reply); err != nil {
		return reply.Result, errors.New("未收到管理员操作结果，请刷新后检查")
	}
	if reply.Error != "" {
		return reply.Result, errors.New(reply.Error)
	}
	return reply.Result, nil
}

// Entered before instance registration, plugins, hotkeys or any UI are started.
func serveAdminTask(id string) {
	conn, err := sysutil.ConnectTask(id)
	if err != nil {
		return
	}
	defer conn.Close()
	var task adminTask
	d := json.NewDecoder(io.LimitReader(conn, maxTaskBytes))
	d.DisallowUnknownFields()
	if d.Decode(&task) != nil || !task.valid() {
		return
	}
	if conn.SetDeadline(time.Now().Add(5*time.Minute)) != nil {
		return
	}
	var reply adminReply
	switch task.Action {
	case "restoreSetting":
		err = optimization.Restore(task.ID)
	case "setting":
		_, err = optimization.Change(task.ID, task.Enabled)
	case "menu", "startup":
		err = management.Set(task.Action, task.ID, task.Enabled, true, true)
	case "restoreIcon":
		_, err = optimization.ChangeExplorer(task.ID, 0)
	case "cleanup":
		if task.Cleanup.UseRecycleBin {
			// MyGo's recycle-bin operation needs its main-thread shell backend.
			// No window, WebView, tray, update plugin or app service is registered.
			if os.Getenv("MYGO_GENERATE") != "" {
				return
			}
			mygo.App.SetName("WinKit")
			mygo.App.WhenReady(func() {
				reply.Result = uninstaller.ApplyMachineCleanup(task.Cleanup)
				mygo.App.Quit()
			})
			err = mygo.App.Run()
		} else {
			reply.Result = uninstaller.ApplyMachineCleanup(task.Cleanup)
		}
	}
	if err != nil {
		reply.Error = err.Error()
	}
	_ = json.NewEncoder(conn).Encode(reply)
}

func cleanSelected(req uninstaller.CleanRequest) (uninstaller.CleanResult, error) {
	return uninstaller.CleanLeftovers(req, filepath.Join(app.store.Dir(), "backups"), func(machine uninstaller.CleanRequest) (uninstaller.CleanResult, error) {
		if sysutil.IsElevated() {
			return uninstaller.ApplyMachineCleanup(machine), nil
		}
		return runAdminTask(adminTask{Action: "cleanup", Cleanup: machine})
	})
}
