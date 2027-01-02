package optimization

import (
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

type testStore struct {
	values                      map[string]any
	writes                      int
	failAt                      int
	ignoreWrites, missing, hide bool
	protectedSearch             bool
}

func (s *testStore) read(path, name string) (any, error) { return s.values[path+"/"+name], nil }
func (s *testStore) write(path, name string, value any) error {
	s.writes++
	if s.writes == s.failAt {
		return windows.ERROR_ACCESS_DENIED
	}
	if !s.ignoreWrites {
		if value == nil {
			delete(s.values, path+"/"+name)
		} else {
			s.values[path+"/"+name] = value
		}
	}
	return nil
}
func (s *testStore) widgetsInstalled() (bool, error) { return !s.missing, nil }
func (s *testStore) searchInSettings(uint32) bool    { return s.protectedSearch }
func (s *testStore) autoHide() (bool, error)         { return s.hide, nil }
func (s *testStore) setAutoHide(hide bool) error     { s.hide = hide; return nil }

var now = time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)

func (s *testStore) set(id string, on bool) error {
	_, err := change(s, 26300, true, id, on, now)
	return err
}
func (s *testStore) item(id string) Setting {
	for _, item := range snapshot(s, 26300, true, now).Items {
		if item.ID == id {
			return item
		}
	}
	panic(id)
}

func TestSettings(t *testing.T) {
	s := &testStore{values: map[string]any{
		`SOFTWARE\Microsoft\SQMClient\Windows/CEIPEnable`:                            uint32(1),
		`SYSTEM\CurrentControlSet\Control\CI\Policy/VerifiedAndReputablePolicyState`: uint32(2),
	}}
	want := map[string]string{"smart": "evaluation", "updates": "on", "widgets": "on", "highlights": "on", "uac": "on", "ceip": "on"}
	state := snapshot(s, 22621, false, now)
	if state.IsAdmin || len(state.Items) != len(want) {
		t.Fatal(state)
	}
	for _, item := range state.Items {
		if want[item.ID] != item.Mode {
			t.Errorf("unexpected mode %+v", item)
		}
		if item.ID == "smart" {
			continue
		}
		for _, on := range []bool{false, true} {
			if err := s.set(item.ID, on); err != nil {
				t.Fatal(err)
			}
			if (s.item(item.ID).Mode == "on") != on {
				t.Errorf("readback %s", item.ID)
			}
		}
	}
}

func TestRejectChanges(t *testing.T) {
	s := &testStore{values: map[string]any{policySystem + "/EnableLUA": uint32(0)}}
	for _, c := range []struct {
		id    string
		build uint32
		admin bool
	}{
		{"unknown", 22621, true}, {"uac", 22621, true}, {"updates", 22621, false}, {"smart", 22621, true}, {"widgets", 19045, true},
	} {
		if _, err := change(s, c.build, c.admin, c.id, false, now); err == nil {
			t.Errorf("unexpected success %+v", c)
		}
	}
	if err := s.set("updates", true); err != nil || s.writes != 0 {
		t.Fatal("unexpected write")
	}
	s.ignoreWrites = true
	if err := s.set("updates", false); err == nil {
		t.Fatal("missing write verification")
	}
}

func TestAdminPromptRestoresLevel(t *testing.T) {
	const prompt = policySystem + "/ConsentPromptBehaviorAdmin"
	for level := uint32(1); level <= 5; level++ {
		s := &testStore{values: map[string]any{policySystem + "/EnableLUA": uint32(1), prompt: level, policySystem + "/PromptOnSecureDesktop": uint32(1)}}
		original := maps.Clone(s.values)
		if err := s.set("uac", false); err != nil || s.values[prompt] != uint32(0) || s.values[policySystem+"/EnableLUA"] != uint32(1) {
			t.Fatal(level, err, s.values)
		}
		if err := s.set("uac", true); err != nil || !maps.Equal(s.values, original) {
			t.Fatal(level, err, s.values)
		}
	}
	s := &testStore{values: map[string]any{prompt: uint32(0)}}
	if err := s.set("uac", true); err != nil || s.values[prompt] != defaultPrompt {
		t.Fatal(s.values)
	}
	s.values[prompt] = uint32(6)
	if err := s.set("uac", false); err == nil {
		t.Fatal("unknown prompt mode")
	}
}

func TestPauseAndResume(t *testing.T) {
	for _, limit := range []any{nil, uint32(35), uint32(7000), uint32(12000)} {
		s := &testStore{values: map[string]any{}}
		if limit != nil {
			s.values[updateUX+"/"+pauseLimit] = limit
		}
		original := maps.Clone(s.values)
		if err := s.set("updates", false); err != nil {
			t.Fatal(err)
		}
		for _, pair := range pauseDates {
			if s.values[updateUX+"/"+pair.start] != now.Format(time.RFC3339) || s.values[updateUX+"/"+pair.end] != "2042-01-01T00:00:00Z" {
				t.Fatal(s.values)
			}
		}
		if !strings.Contains(s.item("updates").Detail, "2042") || updateStatus(s, pauseUntil(time.UTC)).Mode != "on" {
			t.Fatal("unexpected pause state")
		}
		if err := s.set("updates", true); err != nil || !maps.Equal(original, s.values) {
			t.Fatal(err, s.values)
		}
	}
	for i := 1; i <= 9; i++ {
		s := &testStore{values: map[string]any{updateUX + "/" + pauseLimit: uint32(35)}, failAt: i}
		original := maps.Clone(s.values)
		if err := s.set("updates", false); !errors.Is(err, windows.ERROR_ACCESS_DENIED) || !maps.Equal(original, s.values) {
			t.Fatal(i, err, s.values)
		}
	}
	s := &testStore{values: map[string]any{updatePolicy + `\AU/NoAutoUpdate`: uint32(1)}}
	if s.item("updates").Mode != "restricted" || s.set("updates", true) == nil || s.writes != 0 {
		t.Fatal("managed policy changed")
	}
}

func TestWidgets(t *testing.T) {
	s := &testStore{values: map[string]any{widgetPolicy + "/AllowNewsAndInterests": uint32(0)}, missing: true}
	if s.item("widgets").Mode != "missing" || s.set("widgets", true) == nil || s.writes != 0 {
		t.Fatal("missing Web Experience Pack")
	}
	s.missing = false
	s.failAt = 1
	if err := s.set("widgets", true); err == nil || !strings.Contains(err.Error(), "组策略") {
		t.Fatal(err)
	}
	s.values[widgetPolicy+"/DisableWidgetsBoard"] = uint32(0)
	if s.item("widgets").Mode != "restricted" {
		t.Fatal("blocked board was not detected")
	}
}

func TestExplorer(t *testing.T) {
	s := &testStore{values: map[string]any{}}
	for _, tc := range []struct {
		id    string
		value int
	}{{"arrow", 1}, {"oneDrive", 1}, {"search", 4}, {"hidden", -1}, {"chat", 1}, {"unknown", 0}} {
		if changeExplorer(s, 26300, false, tc.id, tc.value) == nil {
			t.Errorf("should reject %v", tc)
		}
	}
	if s.writes != 0 {
		t.Fatal("wrote unauthorized setting")
	}
	for _, d := range explorerOptions {
		if d.path == shellIcons || d.read(s, 26300).Disabled != "" {
			continue
		}
		for index := range d.values {
			if err := changeExplorer(s, 26300, true, d.id, index); err != nil {
				t.Fatal(d.id, err)
			}
			if o := d.read(s, 26300); o.Value != index || o.Disabled != "" {
				t.Fatal(o)
			}
		}
	}
	if s.values[advanced+"/HideFileExt"] != uint32(0) || s.values[advanced+"/Hidden"] != uint32(1) {
		t.Fatal("inverted explorer option")
	}
	s.values[contextMenu+"/"] = "custom"
	if err := changeExplorer(s, 26300, true, "menu", 1); err == nil {
		t.Fatal("overwrote custom menu")
	}
}

func TestTaskbarSearch(t *testing.T) {
	const key = searchPath + "/SearchboxTaskbarMode"
	s := &testStore{values: map[string]any{key: uint32(1)}, protectedSearch: true}
	readSearch := func() ExplorerOption {
		t.Helper()
		for _, o := range getExplorer(s, 26300, false).Options {
			if o.ID == "search" {
				return o
			}
		}
		t.Fatal("missing search")
		return ExplorerOption{}
	}
	if opt := readSearch(); !opt.TaskbarSettings || opt.Value != 1 || opt.Disabled != "" {
		t.Fatal(opt)
	}
	for _, admin := range []bool{false, true} {
		if err := changeExplorer(s, 26300, admin, "search", 2); !errors.Is(err, errSearchSettings) || s.writes != 0 {
			t.Fatal("protected mode must not write", admin, err)
		}
	}
	s.values[key] = uint32(3)
	if opt := readSearch(); opt.Value != 3 || !opt.TaskbarSettings {
		t.Fatal("stale preference", opt)
	}
	s.protectedSearch = false
	s.failAt = 1
	if err := changeExplorer(s, 22631, false, "search", 2); !errors.Is(err, errSearchSettings) || s.values[key] != uint32(3) {
		t.Fatal(err, s.values)
	}
	if err := changeExplorer(s, 22631, false, "search", 2); err != nil || s.values[key] != uint32(2) {
		t.Fatal(err, s.values)
	}
	for mode, label := range []string{"隐藏", "仅搜索图标", "图标和标签", "搜索框"} {
		s.values[searchPolicy+"/SearchOnTaskbarMode"] = uint32(mode)
		o := readSearch()
		if o.TaskbarSettings || !strings.Contains(o.Disabled, label) {
			t.Fatal(mode, o)
		}
		if err := changeExplorer(s, 26300, true, "search", 0); err == nil || s.writes != 2 {
			t.Fatal("policy override", mode)
		}
	}
}

func TestRemovedExplorerOptions(t *testing.T) {
	s := &testStore{values: map[string]any{}}
	for _, id := range []string{"chat", "copilot", "widgetIcon", "ribbon", "protect", "iconsOnly", "emptyDrives", "cloud", "oneDrive", "shield", "arrow"} {
		for _, option := range getExplorer(s, 22000, true).Options {
			if option.ID == id {
				t.Fatal("removed option is still visible", id)
			}
		}
		if err := changeExplorer(s, 22000, true, id, 1); err == nil || s.writes != 0 {
			t.Fatal("removed option is writable", id)
		}
	}
	if s.item("widgets").Mode != "on" {
		t.Fatal("system widget option was removed")
	}
}

func TestLegacyExplorerIconsAreRestoreOnly(t *testing.T) {
	const custom = "custom.ico,0"
	s := &testStore{values: map[string]any{shellIcons + "/29": `C:\WinKit\winkit-transparent.ico,0`, shellIcons + "/77": custom}}
	for _, id := range []string{"arrow", "shield"} {
		if changeExplorer(s, 26300, true, id, 1) == nil || changeExplorer(s, 26300, false, id, 0) == nil {
			t.Fatal("unexpected overlay write", id)
		}
	}
	if changeExplorer(s, 26300, true, "shield", 0) == nil || s.writes != 0 {
		t.Fatal("custom icon should not be changed")
	}
	state := getExplorer(s, 26300, true)
	found := false
	for _, opt := range state.Options {
		if opt.ID == "arrow" {
			found = opt.Value == 1 && opt.Admin
		}
		if opt.ID == "shield" {
			t.Fatal("custom icon should not offer restore")
		}
	}
	if !found {
		t.Fatal("missing restore action")
	}
	if err := changeExplorer(s, 26300, true, "arrow", 0); err != nil {
		t.Fatal(err)
	}
	if s.values[shellIcons+"/29"] != nil || s.values[shellIcons+"/77"] != custom || s.writes != 1 {
		t.Fatal(s.values)
	}
	for _, opt := range getExplorer(s, 26300, true).Options {
		if opt.ID == "arrow" {
			t.Fatal("stale restore action")
		}
	}
}

func TestElevationOnlyForActualMachineChanges(t *testing.T) {
	s := &testStore{values: map[string]any{shellIcons + "/29": overlayFile}}
	for _, id := range []string{"highlights", "widgets", "ceip", "updates", "uac"} {
		on := s.item(id).Mode == "on"
		if _, err := change(s, 26300, false, id, on, now); err != nil {
			t.Fatal("unchanged", id, err)
		}
		if _, err := change(s, 26300, false, id, !on, now); !errors.Is(err, ErrAdminRequired) {
			t.Fatal(id, err)
		}
	}
	for _, id := range []string{"smart", "unknown"} {
		if _, err := change(s, 26300, false, id, true, now); err == nil || errors.Is(err, ErrAdminRequired) {
			t.Fatal(id, err)
		}
	}
	if err := changeExplorer(s, 26300, false, "arrow", 0); !errors.Is(err, ErrAdminRequired) {
		t.Fatal(err)
	}
	if s.writes != 0 {
		t.Fatal("mutated settings before consent")
	}
	if err := changeExplorer(s, 26300, false, "extensions", 1); err != nil || s.writes != 1 {
		t.Fatal("user setting", err)
	}
}
