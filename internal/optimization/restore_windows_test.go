package optimization

import (
	"errors"
	"maps"
	"testing"
)

func TestOriginalSettings(t *testing.T) {
	for _, id := range []string{"highlights", "uac", "updates", "widgets", "ceip"} {
		t.Run(id, func(t *testing.T) {
			s := &testStore{values: map[string]any{policySystem + "/ConsentPromptBehaviorAdmin": uint32(2), updateUX + "/" + pauseLimit: uint32(7)}}
			before := maps.Clone(s.values)
			initial := s.item(id).Mode == "on"
			for _, target := range []bool{!initial, initial, !initial} {
				if _, err := change(tracked{s, id}, 26300, true, id, target, now); err != nil {
					t.Fatal(err)
				}
				if !s.item(id).CanRestore {
					t.Fatal("missing backup")
				}
			}
			if err := restore(s, id, false, 26300); !errors.Is(err, ErrAdminRequired) {
				t.Fatal("missing elevation check", err)
			}
			if err := restore(s, id, true, 26300); err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(s.values, before) {
				t.Fatalf("did not restore original values: %v", s.values)
			}
		})
	}
}

func TestOriginalExplorer(t *testing.T) {
	for _, id := range []string{"menu", "extensions", "suffix", "autoHide", "launch", "align"} {
		t.Run(id, func(t *testing.T) {
			s := &testStore{values: map[string]any{}}
			var index int
			for _, o := range getExplorer(s, 26300, false).Options {
				if o.ID == id && o.Value == 0 {
					index = 1
				}
			}
			if err := changeExplorer(tracked{s, id}, 26300, false, id, index); err != nil {
				t.Fatal(err)
			}
			if err := restore(s, id, false, 26300); err != nil {
				t.Fatal(err)
			}
			if s.hide || len(s.values) != 0 {
				t.Fatal("original absent value not restored", s)
			}
		})
	}
}

func TestBackupFailure(t *testing.T) {
	for _, fail := range []int{1, 2, 3, 4} {
		s := &testStore{values: map[string]any{}, failAt: fail}
		if _, err := change(tracked{s, "updates"}, 26300, true, "updates", false, now); err == nil || len(s.values) != 0 {
			t.Fatalf("write %d not rolled back: %v", fail, s)
		}
	}
	s := &testStore{values: map[string]any{machineBackup + "/uac": "bad"}}
	if err := restore(s, "uac", true, 26300); err == nil || s.writes != 0 {
		t.Fatal("corrupt backup accepted")
	}
	if err := restore(s, "smart", true, 26300); err == nil || s.writes != 0 {
		t.Fatal("unsupported restore accepted")
	}
}
