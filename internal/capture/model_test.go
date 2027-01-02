package capture

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func fixtureModel(contents string) modelFile {
	return modelFile{"onnx/test.onnx", int64(len(contents)), fmt.Sprintf("%x", sha256.Sum256([]byte(contents)))}
}

func TestModelResumeAndOfflineReuse(t *testing.T) {
	const contents = "a small test model"
	dir := t.TempDir()
	f := fixtureModel(contents)
	path := filepath.Join(dir, f.name)
	var progress int64
	report := func(n int64) { progress = n }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/onnx/test.onnx?download=true" {
			t.Errorf("unexpected request %s", r.URL)
		}
		switch r.Header.Get("Range") {
		case "":
			fmt.Fprint(w, contents[:5])
		case "bytes=5-":
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 5-%d/%d", len(contents)-1, len(contents)))
			w.WriteHeader(http.StatusPartialContent)
			fmt.Fprint(w, contents[5:])
		default:
			t.Errorf("unexpected range %s", r.Header.Get("Range"))
		}
	}))
	defer server.Close()
	if err := f.ensure(t.Context(), dir, modelSource{"test", server.URL + "/", "?download=true"}, report); err == nil || progress != 5 {
		t.Fatalf("incomplete download: %v, progress %d", err, progress)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("published partial file")
	}
	if err := f.ensure(t.Context(), dir, modelSource{"test", server.URL + "/", "?download=true"}, report); err != nil || progress != f.size || !f.valid(path) {
		t.Fatalf("resume: %v, progress %d", err, progress)
	}
	server.Close()
	if err := f.ensure(t.Context(), dir, modelSource{"test", server.URL + "/", "?download=true"}, report); err != nil {
		t.Fatal("offline reuse:", err)
	}
}

func TestModelIntegrityAndRetry(t *testing.T) {
	dir := t.TempDir()
	f := fixtureModel("good")
	path := filepath.Join(dir, f.name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("oops"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".part", []byte("xx"), 0600); err != nil {
		t.Fatal(err)
	}
	// A server ignoring Range must replace, not append to, the partial file.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			fmt.Fprint(w, "fake")
			return
		}
		fmt.Fprint(w, "good")
	}))
	defer server.Close()
	ensure := func(ctx context.Context) error {
		return f.ensure(ctx, dir, modelSource{base: server.URL + "/"}, func(int64) {})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(ensure(ctx), context.Canceled) {
		t.Fatal("cancelled request was not stopped")
	}
	if err := ensure(t.Context()); !errors.Is(err, errModelIntegrity) {
		t.Fatalf("integrity: %v", err)
	}
	if _, err := os.Stat(path + ".part"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("corrupt partial file retained")
	}
	if err := ensure(t.Context()); err != nil || !f.valid(path) {
		t.Fatalf("retry: %v", err)
	}
}

func TestModelSwitchesSource(t *testing.T) {
	for _, mode := range []string{"unavailable", "interrupted", "corrupt"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			f := fixtureModel("abcdef")
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.RequestURI() {
				case "/mirror/onnx/test.onnx":
					switch mode {
					case "unavailable":
						w.WriteHeader(http.StatusServiceUnavailable)
					case "interrupted":
						w.Header().Set("Content-Length", "6")
						fmt.Fprint(w, "abc")
					case "corrupt":
						fmt.Fprint(w, "broken")
					}
				case "/official/onnx/test.onnx?download=true":
					if mode == "interrupted" {
						if r.Header.Get("Range") != "bytes=3-" {
							t.Error("missing cross-source resume")
						}
						w.Header().Set("Content-Range", "bytes 3-5/6")
						w.WriteHeader(http.StatusPartialContent)
						fmt.Fprint(w, "def")
					} else {
						if r.Header.Get("Range") != "" {
							t.Error("unexpected partial file")
						}
						fmt.Fprint(w, "abcdef")
					}
				default:
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			sources := [2]modelSource{
				{"mirror", server.URL + "/mirror/", ""},
				{"official", server.URL + "/official/", "?download=true"},
			}
			var first, last string
			err := f.ensureFromSources(t.Context(), dir, &sources, func(name string, n int64) {
				if first == "" {
					first = name
				}
				last = name
			})
			if err != nil || !f.valid(filepath.Join(dir, f.name)) {
				t.Fatalf("fallback failed: %v", err)
			}
			if first != "mirror" || last != "official" || sources[0].name != "official" {
				t.Fatalf("wrong source order %q -> %q, preferred %q", first, last, sources[0].name)
			}
		})
	}
}

func TestModelCancelDoesNotSwitchSource(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sources := modelSources
	err := fixtureModel("test").ensureFromSources(ctx, t.TempDir(), &sources, func(source string, n int64) {
		if source != modelSources[0].name {
			t.Error("switched source after cancellation")
		}
		cancel()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestModelProtocolOnlyServesPreparedFiles(t *testing.T) {
	dir := t.TempDir()
	m := &TranslationModel{current: &modelJob{dir: dir}}
	for _, file := range []string{"config.json", "other.json"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest("GET", "/opus-mt-en-zh/"+name, nil))
		if w.Code != want {
			t.Errorf("%s returned %d, want %d", name, w.Code, want)
		}
	}
	check("config.json", 404)
	m.current.progress.State = "ready"
	check("config.json", 200)
	check("other.json", 404)
	check("../config.json", 404)
}

func TestCachedModelDoesNotStartDownload(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LocalAppData", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	cache, err := os.UserCacheDir()
	if err != nil || cache != dir {
		t.Skip("cache directory not isolated")
	}
	if status := CachedModel(); status.State != "idle" || status.Done != 0 {
		t.Fatal(status)
	}
	base := filepath.Join(dir, "WinKit", "models", "opus-mt-en-zh", modelRevision)
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "config.json.part"), []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	if status := CachedModel(); status.State != "partial" || status.Done != 7 {
		t.Fatal(status)
	}
}

func TestTranslationUpgradeDownloadsOnlyEngine(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("LocalAppData", cache)
	t.Setenv("XDG_CACHE_HOME", cache)
	if dir, err := os.UserCacheDir(); err != nil || dir != cache {
		t.Skip("cache directory not isolated")
	}
	model, engine := fixtureModel("model"), fixtureModel("wasm")
	engine.name = engineName
	dir := filepath.Join(cache, "WinKit", "models", "opus-mt-en-zh", modelRevision)
	if err := os.MkdirAll(filepath.Join(dir, "onnx"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, model.name), []byte("model"), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/engine/"+engineName {
			t.Errorf("unexpected download %s", r.URL)
		}
		fmt.Fprint(w, "wasm")
	}))
	defer server.Close()
	files, models, engines := modelFiles, modelSources, engineSources
	t.Cleanup(func() { modelFiles, modelSources, engineSources = files, models, engines })
	modelFiles = []modelFile{model, engine}
	for i := range modelSources {
		modelSources[i].base = server.URL + "/model/"
		engineSources[i].base = server.URL + "/engine/"
	}
	if p := CachedModel(); p.State != "partial" || p.Done != model.size || p.Total != model.size+engine.size {
		t.Fatal(p)
	}
	prepare := func() *TranslationModel {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		m := &TranslationModel{current: &modelJob{cancel: cancel, progress: ModelProgress{Total: model.size + engine.size}}}
		m.prepare(ctx, m.current)
		if p := m.Status(false); p.State != "ready" || p.Done != p.Total {
			t.Fatal(p)
		}
		return m
	}
	prepare()
	server.Close()
	if p := CachedModel(); p.State != "cached" || p.Done != p.Total {
		t.Fatal(p)
	}
	m := prepare() // No network available.
	serve := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest("GET", "/opus-mt-en-zh/"+engineName, nil))
		return w
	}
	if w := serve(); w.Code != 200 || w.Header().Get("Content-Type") != "application/wasm" || w.Body.String() != "wasm" {
		t.Fatalf("invalid engine response %d %s", w.Code, w.Body)
	}
	if err := os.WriteFile(filepath.Join(dir, engineName), []byte("fake"), 0600); err != nil {
		t.Fatal(err)
	}
	if w := serve(); w.Code != 500 || w.Body.String() == "fake" {
		t.Fatal("served modified engine")
	}
}
