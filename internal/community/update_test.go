package community

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRefresh(t *testing.T) {
	dir := t.TempDir()
	initial := Load(dir)
	next := bytes.ReplaceAll(bundled, []byte("minipage.exe"), []byte("another.exe"))
	var downloads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		src := strings.Split(req.URL.Path, "/")[1]
		if src == "offline" {
			http.Error(w, "offline", 503)
			return
		}
		data := next
		if src == "old" {
			data = bundled
		}
		if src == "bad" {
			data = []byte("bad format")
		}
		if src == "huge" {
			data = bytes.Repeat([]byte("x"), maxSize+1)
		}
		if strings.HasSuffix(req.URL.Path, "_sha256") {
			_, _ = w.Write([]byte("SHA256:" + digest(data)))
			return
		}
		downloads.Add(1)
		if src == "corrupt" {
			data = []byte("wrong data")
		}
		_, _ = w.Write(data)
	}))
	defer srv.Close()
	refresh := func(s Snapshot, a, b, c string) (Snapshot, error) {
		return s.refresh(t.Context(), []string{srv.URL + "/" + a + "/", srv.URL + "/" + b + "/", srv.URL + "/" + c + "/"})
	}
	for _, tc := range [][3]string{{"new", "offline", "offline"}, {"offline", "new", "new"}, {"corrupt", "old", "new"}, {"offline", "corrupt", "new"}} {
		s, err := refresh(initial, tc[0], tc[1], tc[2])
		if err != nil || s.Digest != digest(next) || s.Checked.IsZero() {
			t.Fatalf("%v: %v", tc, err)
		}
		if err = s.Save(dir); err != nil {
			t.Fatal(err)
		}
	}
	cached := Load(dir)
	if !bytes.Equal(cached.Data, next) || cached.Checked.IsZero() {
		t.Fatal("cache not restored")
	}
	downloads.Store(0)
	if _, err := refresh(cached, "new", "offline", "offline"); err != nil || downloads.Load() != 0 {
		t.Fatal("unchanged feed downloaded again")
	}
	for _, tc := range [][3]string{{"offline", "new", "old"}, {"offline", "new", "offline"}, {"offline", "offline", "offline"}, {"corrupt", "old", "offline"}, {"bad", "new", "new"}, {"huge", "new", "new"}} {
		s, err := refresh(initial, tc[0], tc[1], tc[2])
		if err == nil || s.Rules != initial.Rules || !s.Checked.IsZero() {
			t.Fatalf("invalid update accepted: %v", tc)
		}
	}
	if _, err := refresh(cached, "offline", "old", "old"); err == nil {
		t.Fatal("stale mirror downgrade")
	}
	cached.Digest = initial.Digest
	if err := cached.Save(dir); err != nil {
		t.Fatal(err)
	}
	if Load(dir).Digest != initial.Digest {
		t.Fatal("bad checksum accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, cacheFile), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if !Load(dir).Checked.IsZero() {
		t.Fatal("corrupt cache accepted")
	}
}
