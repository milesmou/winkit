package optimization

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestToolRegistration(t *testing.T) {
	for _, tool := range tools {
		for _, menu := range []bool{false, true} {
			s := &testStore{values: map[string]any{"unrelated": "preserved"}}
			orig := maps.Clone(s.values)
			path := `C:\测试 apps\` + tool.name + ".exe"
			if err := tool.change(s, path, menu, true); err != nil {
				t.Fatal(err)
			}
			if got := s.values[tool.managedCommand(menu)+"/"]; got != `"`+path+`" "%1"` {
				t.Fatal(got)
			}
			for k := range s.values {
				if k != "unrelated" && (!strings.HasPrefix(k, `HKCU\`) || strings.Contains(k, "UserChoice")) {
					t.Fatal(k)
				}
			}
			if !menu {
				if got := s.values[`HKCU\`+regApps+"/"+tool.label()]; got != tool.caps() {
					t.Fatal(got)
				}
				for _, ext := range tool.extensions {
					if got := s.values[`HKCU\`+tool.caps()+`\FileAssociations/`+ext]; got != tool.prog() {
						t.Fatal(got)
					}
				}
			}
			if err := tool.change(s, path, menu, true); err != nil {
				t.Fatal(err)
			}
			changed := `D:\Portable\` + tool.name + ".exe"
			if err := tool.change(s, changed, menu, true); err != nil {
				t.Fatal(err)
			}
			if cmd := s.values[tool.managedCommand(menu)+"/"].(string); commandExe(cmd) != changed {
				t.Fatal(cmd)
			}
			if err := tool.change(s, "", menu, false); err != nil || !maps.Equal(orig, s.values) {
				t.Fatal(err, s.values)
			}
			for i := 1; i <= len(tool.entries(path, menu)); i++ {
				s.writes = 0
				s.failAt = i
				if err := tool.change(s, path, menu, true); err == nil || !maps.Equal(orig, s.values) {
					t.Fatal(i, err, s.values)
				}
			}
			s.failAt = 0
			s.values[tool.managedCommand(menu)+"/"] = `"C:\Other.exe" "%1"`
			snapshot := maps.Clone(s.values)
			for _, enable := range []bool{true, false} {
				if err := tool.change(s, path, menu, enable); err == nil || !maps.Equal(snapshot, s.values) {
					t.Fatal(err, s.values)
				}
			}
		}
	}
}

func TestToolSelection(t *testing.T) {
	dir := t.TempDir()
	for _, tool := range tools {
		path := filepath.Join(dir, tool.name+".exe")
		if tool.valid(path) {
			t.Fatal("missing program accepted")
		}
		if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
		if !tool.valid(path) || tool.valid(filepath.Base(path)) || tool.valid(`\\host\share\`+tool.name+".exe") || tool.valid(filepath.Join(dir, "other.exe")) {
			t.Fatal(path)
		}
		if err := os.Remove(path); err != nil || tool.valid(path) {
			t.Fatal("removed program still available", err)
		}
	}
	if _, err := lookupTool("other"); err == nil {
		t.Fatal("unknown tool accepted")
	}
	const id = "40174MouriNaruto.NanaZip_gnj4mf6z9tkrc!NanaZip"
	if !NanaApp(id) || NanaApp("example.nanazip_fake!App") || NanaApp("40174MouriNaruto.NanaZipPreview_abc!App") {
		t.Fatal("NanaZip package matching")
	}
	if _, err := ToolSettings("unknown", id); err == nil {
		t.Fatal("unknown app settings")
	}
}
