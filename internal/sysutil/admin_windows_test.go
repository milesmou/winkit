package sysutil

import "testing"

func TestRestartRoutes(t *testing.T) {
	const pid = restartFlag + "5846"
	for _, tt := range []struct {
		args                   []string
		optimization, explorer bool
	}{
		{nil, false, false}, {[]string{pid}, false, false},
		{[]string{pid, optimizationFlag}, true, false},
		{[]string{pid, explorerFlag}, true, true},
		{[]string{explorerFlag}, false, false},
		{[]string{pid, explorerFlag, "extra"}, false, false},
		{[]string{pid, "--other"}, false, false},
	} {
		if ReopensExplorer(tt.args) != tt.explorer || ReopensOptimization(tt.args) != tt.optimization {
			t.Error(tt.args)
		}
	}
}
