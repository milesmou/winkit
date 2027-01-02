package main

import "testing"

func TestTaskAllowlist(t *testing.T) {
	for _, task := range []adminTask{
		{Action: "exec"}, {Action: "setting", ID: "smart"}, {Action: "restoreIcon", ID: "menu"},
		{Action: "restoreIcon", ID: "arrow", Enabled: true}, {Action: "cleanup"}, {},
	} {
		if task.valid() {
			t.Error("unexpected action", task)
		}
	}
	for _, task := range []adminTask{{Action: "restoreIcon", ID: "shield"}, {Action: "setting", ID: "widgets", Enabled: true}} {
		if !task.valid() {
			t.Error("rejected task", task)
		}
	}
}
