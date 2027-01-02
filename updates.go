package main

import (
	"errors"

	"github.com/egoist/mygo/plugins/updater"
)

// MyGo persists the schedule, skipped version and install preference in updater.json.
type UpdatePreferences struct {
	Mode      string `json:"mode"`
	Available string `json:"available"`
	LastCheck string `json:"lastCheck"`
}

func updatePreferences() UpdatePreferences {
	app.startUpdates()
	p := UpdatePreferences{Mode: "manual", Available: updater.AvailableVersion()}
	if updater.AutomaticChecks() {
		p.Mode = "check"
		if updater.AutomaticDownloads() {
			p.Mode = "install"
		}
	}
	if last := updater.LastCheck(); !last.IsZero() {
		p.LastCheck = last.Local().Format("2006-01-02 15:04")
	}
	return p
}

func (AppService) CheckForUpdates() {
	app.startUpdates()
	updater.CheckForUpdates()
}

func (AppService) SetUpdateMode(mode string) (UpdatePreferences, error) {
	app.startUpdates()
	switch mode {
	case "manual", "check", "install":
		updater.SetAutomaticDownloads(mode == "install")
		updater.SetAutomaticChecks(mode != "manual")
		return updatePreferences(), nil
	default:
		return UpdatePreferences{}, errors.New("未知的应用更新方式")
	}
}
