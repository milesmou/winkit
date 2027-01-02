package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
	"winkit/internal/config"
	"winkit/internal/management"
)

type PopupService struct{}
type popupTarget struct {
	window windows.HWND
	rule   config.PopupRule
}
type PopupState struct {
	Allow       []string           `json:"allow"`
	Community   bool               `json:"community"`
	Checking    bool               `json:"checking"`
	Checked     string             `json:"checked"`
	UpdateError string             `json:"updateError"`
	Enabled     bool               `json:"enabled"`
	Rules       []config.PopupRule `json:"rules"`
	Error       string             `json:"error"`
}

// Hook lifetime and status are owned by the main thread.
var popupError string

func popupState() PopupState {
	cfg := app.store.Get()
	state := PopupState{Allow: append([]string{}, cfg.PopupAllow...), Enabled: cfg.PopupEnabled, Rules: cfg.PopupRules, Error: popupError,
		Community: cfg.PopupCommunity, Checking: subscription.cancel != nil, UpdateError: subscription.failure}
	if when := subscription.snapshot.Checked; !when.IsZero() {
		state.Checked = when.Local().Format("01-02 15:04")
	}
	return state
}

func applyPopups() {
	cfg := app.store.Get()
	subscription.sync(cfg)
	popupError = ""
	if err := management.ApplyPopups(cfg, subscription.snapshot.Rules); err != nil {
		popupError = err.Error()
	}
}

func emitPopups() PopupState {
	state := popupState()
	if app.mainWin != nil {
		_ = PopupsChanged.Emit(app.mainWin, state)
	}
	return state
}

func (PopupService) GetState() (state PopupState) {
	mygo.RunOnMain(func() { state = popupState() })
	return
}

func updatePopups(change func(*config.Settings)) (PopupState, error) {
	if _, err := app.store.Update(change); err != nil {
		return PopupState{}, err
	}
	var state PopupState
	mygo.RunOnMain(func() {
		if app.quitting {
			return
		}
		applyPopups()
		state = emitPopups()
	})
	return state, nil
}

func (PopupService) SetEnabled(enabled bool) (PopupState, error) {
	return updatePopups(func(s *config.Settings) { s.PopupEnabled = enabled })
}

func (PopupService) SetRule(id string, enabled bool) (PopupState, error) {
	return updatePopups(func(s *config.Settings) {
		for i := range s.PopupRules {
			if s.PopupRules[i].ID == id {
				s.PopupRules[i].Enabled = enabled
				break
			}
		}
	})
}

func (PopupService) RemoveRule(id string) (PopupState, error) {
	return updatePopups(func(s *config.Settings) {
		for i, r := range s.PopupRules {
			if r.ID == id {
				s.PopupRules = append(s.PopupRules[:i], s.PopupRules[i+1:]...)
				break
			}
		}
		if len(s.PopupRules) == 0 && !s.PopupCommunity {
			s.PopupEnabled = false
		}
	})
}

func (PopupService) Pick() error { return startOverlay(true, true) }

func addPopup(s *config.Settings, rule config.PopupRule) {
	s.PopupEnabled = true
	for i, r := range s.PopupRules {
		if management.SamePopup(rule, r) {
			s.PopupRules[i].Enabled = true
			return
		}
	}
	rule.ID = newRuleID("p")
	rule.Enabled = true
	s.PopupRules = append(s.PopupRules, rule)
}

// Only an index from the current frozen picker can be selected. The web page
// cannot supply a native window handle, executable path or matching pattern.
func (PopupService) Select(ctx context.Context, index int) (bool, error) {
	s, err := session(ctx)
	if err != nil {
		return false, err
	}
	if index < 0 || index >= len(s.popupTargets) {
		return false, errors.New("请选择弹窗")
	}
	target := s.popupTargets[index]
	r := target.rule
	if r.Path == "" {
		return false, errors.New("请选择普通应用的独立弹窗。主窗口、系统窗口和标准对话框不支持拦截。")
	}
	if slices.ContainsFunc(app.store.Get().PopupAllow, func(path string) bool { return strings.EqualFold(path, r.Path) }) {
		return false, errors.New("此程序在白名单中，请先移出白名单")
	}
	title := r.Title
	if title == "" {
		title = "无标题"
	}
	detail := fmt.Sprintf("程序：%s\n标题：%s\n类型：%s · %d × %d\n\n将请求关闭当前弹窗，并在此后自动关闭匹配的窗口。请确认这不是需要保留的提示。", r.Path, title, r.Class, r.Width, r.Height)
	if cfg := app.store.Get(); !cfg.PopupEnabled && (len(cfg.PopupRules) > 0 || cfg.PopupCommunity) {
		detail += "\n确认后还会恢复已启用的其他规则。"
	}
	answer, err := mygo.Dialog.Message(mygo.MessageOptions{Parent: s.win, Type: mygo.MessageQuestion, Title: "弹窗拦截", Message: "拦截 " + filepath.Base(r.Path) + " 的此类弹窗？", Detail: detail, Buttons: []string{"取消", "确认拦截"}, CancelButton: 0, DefaultButton: 0})
	if err != nil || answer.Button != 1 {
		return false, err
	}
	if currentCapture.Load() != s {
		return false, errors.New("选取已结束")
	}
	state, err := updatePopups(func(cfg *config.Settings) { addPopup(cfg, r) })
	if err != nil {
		return false, err
	}
	if state.Error != "" {
		return false, errors.New(state.Error)
	}
	management.CheckPopup(target.window)
	return true, nil
}

func (PopupService) AddAllowed(ctx context.Context) (PopupState, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: mygo.CallerWindow(ctx), Title: "选择始终放行的程序 (.exe)", ButtonLabel: "加入白名单"})
	if err != nil || len(paths) == 0 {
		return PopupService{}.GetState(), err
	}
	path := filepath.Clean(paths[0])
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".exe") {
		return PopupState{}, errors.New("请选取程序的 .exe 文件")
	}
	return updatePopups(func(s *config.Settings) {
		if !slices.ContainsFunc(s.PopupAllow, func(p string) bool { return strings.EqualFold(p, path) }) {
			s.PopupAllow = append(s.PopupAllow, path)
		}
	})
}

func (PopupService) RemoveAllowed(path string) (PopupState, error) {
	return updatePopups(func(s *config.Settings) {
		s.PopupAllow = slices.DeleteFunc(s.PopupAllow, func(p string) bool { return strings.EqualFold(p, path) })
	})
}
