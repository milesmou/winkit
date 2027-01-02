package main

import (
	"strings"
	"testing"
)

func TestTaskAllowlist(t *testing.T) {
	for _, task := range []adminTask{
		{Action: "menu", ID: "arbitrary registry path"}, {Action: "startup", ID: strings.Repeat("z", 64)}, {Action: "exec"}, {Action: "setting", ID: "smart"}, {Action: "restoreIcon", ID: "menu"},
		{Action: "restoreIcon", ID: "arrow", Enabled: true}, {Action: "cleanup"}, {},
	} {
		if task.valid() {
			t.Error("unexpected action", task)
		}
	}
	for _, task := range []adminTask{{Action: "menu", ID: strings.Repeat("a", 64)}, {Action: "startup", ID: strings.Repeat("0", 64)}, {Action: "restoreIcon", ID: "shield"}, {Action: "setting", ID: "widgets", Enabled: true}} {
		if !task.valid() {
			t.Error("rejected task", task)
		}
	}
}
