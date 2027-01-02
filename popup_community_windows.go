package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"winkit/internal/community"
	"winkit/internal/config"
)

// All subscription state is owned by the MyGo main thread. Downloads use
// immutable snapshots, and a paused or superseded job cannot publish results.
type popupSubscription struct {
	snapshot community.Snapshot
	timer    *time.Timer
	cancel   context.CancelFunc
	failure  string
}

var subscription popupSubscription

func (p *popupSubscription) stop() {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.failure = ""
}

func (p *popupSubscription) schedule(delay time.Duration) {
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		mygo.RunOnMain(func() {
			if p.timer != timer || app.quitting {
				return
			}
			p.check()
			emitPopups()
		})
	})
	p.timer = timer
}

func (p *popupSubscription) sync(cfg config.Settings) {
	if !cfg.PopupCommunity || !cfg.PopupEnabled {
		p.stop()
		return
	}
	if p.snapshot.Rules == nil {
		p.snapshot = community.Load(app.store.Dir())
	}
	if p.timer != nil || p.cancel != nil {
		return
	}
	delay := time.Until(p.snapshot.Checked.Add(24 * time.Hour))
	if delay > 0 {
		p.schedule(delay)
	} else {
		p.check()
	}
}

func (p *popupSubscription) check() {
	cfg := app.store.Get()
	if p.cancel != nil || !cfg.PopupCommunity || !cfg.PopupEnabled || app.quitting {
		return
	}
	p.stop()
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	current := p.snapshot
	go func() {
		next, err := current.Refresh(ctx)
		mygo.RunOnMain(func() {
			if ctx.Err() != nil || app.quitting {
				return
			}
			cancel()
			p.cancel = nil
			if err == nil {
				// Serialize cache replacement with opt-out and manual refresh.
				if saveErr := next.Save(app.store.Dir()); saveErr != nil {
					p.failure = "无法保存社区规则"
				} else {
					p.snapshot = next
				}
			} else {
				p.failure = err.Error()
			}
			if p.failure != "" {
				p.schedule(time.Hour)
			} else {
				p.schedule(24 * time.Hour)
				if current.Digest != next.Digest {
					applyPopups()
				}
			}
			emitPopups()
		})
	}()
}

func (PopupService) SetCommunity(enabled bool) (PopupState, error) {
	return updatePopups(func(s *config.Settings) {
		s.PopupCommunity = enabled
		if enabled {
			s.PopupEnabled = true
		} else if len(s.PopupRules) == 0 {
			s.PopupEnabled = false
		}
	})
}

func (PopupService) RefreshCommunity() (state PopupState) {
	mygo.RunOnMain(func() {
		subscription.check()
		state = emitPopups()
	})
	return
}
