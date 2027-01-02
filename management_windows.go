package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"winkit/internal/management"
	"winkit/internal/sysutil"
)

type ManagementService struct{}

// Accept exactly one local filename. Explorer never authorizes closing a process.
func unlockTarget(args []string) string {
	if len(args) != 2 || args[0] != management.UnlockFlag {
		return ""
	}
	file := args[1]
	if !filepath.IsAbs(file) || len(filepath.VolumeName(file)) != 2 || strings.ContainsAny(file[2:], ":\"\x00") {
		return ""
	}
	return filepath.Clean(file)
}

func (ManagementService) UnlockMenu() (management.Entry, error) {
	return management.UnlockMenu()
}

func (ManagementService) ListItems(kind string) ([]management.Entry, error) {
	return management.List(kind)
}

func (ManagementService) SetItem(kind, id string, enabled bool) ([]management.Entry, error) {
	err := management.Set(kind, id, enabled, sysutil.IsElevated(), false)
	if errors.Is(err, management.ErrAdmin) {
		_, err = runAdminTask(adminTask{Action: kind, ID: id, Enabled: enabled})
	}
	if err != nil {
		return nil, err
	}
	if kind == "startup" {
		mygo.RunOnMain(func() { app.syncTrayMenu() })
	}
	return management.List(kind)
}

func (ManagementService) OpenStartupSettings() error {
	return mygo.Shell.OpenExternal("ms-settings:startupapps")
}

func (ManagementService) PickFile(ctx context.Context) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: mygo.CallerWindow(ctx), Title: "选择被占用的文件", ButtonLabel: "检查占用"})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (ManagementService) FileOwners(path string) ([]management.Owner, error) {
	return management.Owners(path)
}

func (ManagementService) CloseOwner(ctx context.Context, path, id string) (bool, error) {
	owners, err := management.Owners(path)
	if err != nil {
		return false, err
	}
	for _, o := range owners {
		if o.ID != id || o.Reason != "" {
			continue
		}
		result, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent: mygo.CallerWindow(ctx), Type: mygo.MessageWarning, Title: "解除文件占用",
			Message: fmt.Sprintf("请求关闭 %s 的所有窗口？", o.Name),
			Detail:  fmt.Sprintf("%s（PID %d）\n文件：%s\n请先保存该程序中所有未保存的工作。", o.Image, o.PID, path),
			Buttons: []string{"取消", "请求关闭"}, DefaultButton: 0, CancelButton: 0,
		})
		if err != nil || result.Button != 1 {
			return false, err
		}
		if err = management.RequestClose(path, id); err != nil {
			return false, err
		}
		time.Sleep(500 * time.Millisecond)
		return true, nil
	}
	return false, errors.New("占用状态已变化，请刷新后重试")
}
