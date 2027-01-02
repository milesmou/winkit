package safefile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestPublishOnlyCompleteFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "existing.mp4")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	full := errors.New("disk full")
	err := Write(path, func(w io.Writer) error { _, _ = io.WriteString(w, "partial"); return full })
	if !errors.Is(err, full) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
		t.Fatal(string(data), err)
	}
	if err := WriteBytes(path, []byte("complete")); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "complete" {
		t.Fatal(string(data), err)
	}
	if err := WriteBytes(dir, []byte("bad")); err == nil {
		t.Fatal("replaced directory")
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Fatal(files)
	}
}
