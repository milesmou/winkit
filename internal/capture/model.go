package capture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Only fixed, versioned translation assets are requested. No OCR data enters the downloader.
const modelRevision = "046f55aec303cdee3e0318604406d4df20f1e8ea"
const mirrorRevision = "563922a09e0e294a0f5785bffdaa758732da3714"
const downloadIdleTimeout = 20 * time.Second

// Match the ONNX loader bundled by translate.worker.ts. Keep the model revision
// independent so engine upgrades can reuse the six existing model files.
const engineVersion = "1.22.0-dev.20250409-89f8206ba4"
const engineName = "ort-wasm-simd-threaded.wasm"

var engineSources = [2]modelSource{
	{"翻译引擎 · npmmirror", "https://registry.npmmirror.com/onnxruntime-web/" + engineVersion + "/files/dist/", ""},
	{"翻译引擎 · jsDelivr", "https://cdn.jsdelivr.net/npm/onnxruntime-web@" + engineVersion + "/dist/", ""},
}

type modelSource struct {
	name, base, suffix string
}

// Both revisions contain the same six files, so the cache and .part files
// remain valid across source changes and upgrades from the single-source build.
var modelSources = [2]modelSource{
	{"魔搭 ModelScope", "https://modelscope.cn/models/Xenova/opus-mt-en-zh/resolve/" + mirrorRevision + "/", ""},
	{"Hugging Face", "https://huggingface.co/Xenova/opus-mt-en-zh/resolve/" + modelRevision + "/", "?download=true"},
}

type modelFile struct {
	name   string
	size   int64
	digest string
}

var modelFiles = []modelFile{
	{"config.json", 1503, "4727d1229a04f95bf6f39abf949d8080615433d99d6ebd85f81c09edd247d5fa"},
	{"generation_config.json", 293, "b743baabb7da4c1a2f19fe558bd6b4c0c7c3b0762fcb5ca7a48fe5a2c2219803"},
	{"tokenizer_config.json", 282, "a914596e6bff113a8428d4793b586da87cd0b95697a0e72aba90cc1d95858481"},
	{"tokenizer.json", 6380952, "d0c7da27056e8f42adce9e76d8e792e5daa64e15f5acd2e7aabf0121877dd4c1"},
	{"onnx/encoder_model_quantized.onnx", 52899742, "d3b7912bf6a9bd27e4c074c2df91d4ff3d5b4bc5f7f6c8d7cc9c805c98fbafee"},
	{"onnx/decoder_model_merged_quantized.onnx", 60212804, "023be4f841f4c47cd65fffcbaa81c0d99d7f7e0138f7ba0e03fa220a4e688aff"},
	{engineName, 11133407, "f061472c6e77d6d50d079aacdc0ff9b63fee287ddd2cbf46cf62438d3891de2b"},
}

type ModelProgress struct {
	Done   int64  `json:"done"`
	Total  int64  `json:"total"`
	State  string `json:"state"`
	Source string `json:"source"`
	Error  string `json:"error"`
}

type TranslationModel struct {
	mu      sync.Mutex
	current *modelJob
}

type modelJob struct {
	cancel   context.CancelFunc
	dir      string
	progress ModelProgress
}

// A new capture can start while a cancelled download still has its .part file open.
var modelWriter sync.Mutex

func (m *TranslationModel) Status(start bool) ModelProgress {
	m.mu.Lock()
	defer m.mu.Unlock()
	if start && (m.current == nil || m.current.progress.State == "error") {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		j := &modelJob{cancel: cancel, progress: ModelProgress{State: "checking"}}
		for _, f := range modelFiles {
			j.progress.Total += f.size
		}
		m.current = j
		go m.prepare(ctx, j)
	}
	if m.current == nil {
		return ModelProgress{State: "idle"}
	}
	return m.current.progress
}

// Retry on explicit download when the previous cache was manually removed.
func (m *TranslationModel) Prefetch() ModelProgress {
	m.mu.Lock()
	if m.current != nil && m.current.progress.State == "ready" {
		m.current = nil
	}
	m.mu.Unlock()
	return m.Status(true)
}

func (m *TranslationModel) Cancel() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != nil && m.current.progress.State != "ready" {
		m.current.cancel()
		m.current = nil
	}
}

func (m *TranslationModel) prepare(ctx context.Context, j *modelJob) {
	defer j.cancel()
	modelWriter.Lock()
	defer modelWriter.Unlock()
	dir, err := os.UserCacheDir()
	if err == nil {
		dir = filepath.Join(dir, "WinKit", "models", "opus-mt-en-zh", modelRevision)
		models, engine := modelSources, engineSources
		var completed int64
		for _, f := range modelFiles {
			if err = ctx.Err(); err != nil {
				break
			}
			sources := &models
			if f.name == engineName {
				sources = &engine
			}
			err = f.ensureFromSources(ctx, dir, sources, func(source string, n int64) {
				m.mu.Lock()
				j.progress.State = "downloading"
				j.progress.Source = source
				j.progress.Done = completed + n
				m.mu.Unlock()
			})
			if err != nil {
				break
			}
			completed += f.size
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		j.progress.State = "error"
		j.progress.Error = "离线翻译资源下载失败，请检查网络后重试。已下载的部分会保留。"
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			j.progress.Error = "无法读写离线翻译缓存，请检查磁盘空间和目录权限。"
		} else if errors.Is(err, errModelIntegrity) {
			j.progress.Error = "离线翻译文件校验失败，请重试下载。"
		}
		return
	}
	j.dir = dir
	j.progress.State = "ready"
	j.progress.Done = j.progress.Total
}

func (m *TranslationModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	j := m.current
	ready := j != nil && j.progress.State == "ready"
	m.mu.Unlock()
	if ready {
		for _, f := range modelFiles {
			if r.URL.Path == "/opus-mt-en-zh/"+f.name {
				w.Header().Set("Access-Control-Allow-Origin", "*")
				w.Header().Set("Cache-Control", "no-store")
				path := filepath.Join(j.dir, f.name)
				if f.name == engineName {
					f.serveEngine(w, r, path)
					return
				}
				http.ServeFile(w, r, path)
				return
			}
		}
	}
	http.NotFound(w, r)
}

// The engine is executable. Serve the exact bytes we verify, even if the
// cached file was replaced after the initial download check.
func (f modelFile) serveEngine(w http.ResponseWriter, r *http.Request, path string) {
	file, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	var data bytes.Buffer
	data.Grow(int(f.size) + 1)
	n, err := io.Copy(&data, io.LimitReader(file, f.size+1))
	if err != nil || n != f.size || fmt.Sprintf("%x", sha256.Sum256(data.Bytes())) != f.digest {
		http.Error(w, "invalid translation engine", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/wasm")
	http.ServeContent(w, r, f.name, time.Time{}, bytes.NewReader(data.Bytes()))
}

var errModelIntegrity = errors.New("invalid model file")

func (f modelFile) valid(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || stat.Size() != f.size {
		return false
	}
	h := sha256.New()
	_, err = io.Copy(h, file)
	return err == nil && fmt.Sprintf("%x", h.Sum(nil)) == f.digest
}

func (f modelFile) ensureFromSources(ctx context.Context, dir string, sources *[2]modelSource, progress func(string, int64)) error {
	var err error
	for i, source := range sources {
		err = f.ensure(ctx, dir, source, func(n int64) { progress(source.name, n) })
		if err == nil {
			// Prefer the working endpoint for the rest of this download only.
			if i != 0 {
				sources[0], sources[i] = sources[i], sources[0]
			}
			return nil
		}
		var pathErr *os.PathError
		var linkErr *os.LinkError
		if ctx.Err() != nil || errors.As(err, &pathErr) || errors.As(err, &linkErr) {
			return err
		}
	}
	return err
}

func (f modelFile) ensure(ctx context.Context, dir string, source modelSource, progress func(int64)) error {
	path := filepath.Join(dir, f.name)
	if f.valid(path) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	part := path + ".part"
	var offset int64
	if info, err := os.Stat(part); err == nil {
		if info.Size() < f.size {
			offset = info.Size()
		} else if f.valid(part) {
			return os.Rename(part, path)
		}
	}
	progress(offset)
	// Switch on a stalled connection without penalizing slow but active transfers.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	idle := time.AfterFunc(downloadIdleTimeout, cancel)
	defer idle.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source.base+f.name+source.suffix, nil)
	if err != nil {
		return err
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	flags := os.O_CREATE | os.O_WRONLY
	switch {
	case resp.StatusCode == http.StatusOK:
		offset = 0
		flags |= os.O_TRUNC
	case offset > 0 && resp.StatusCode == http.StatusPartialContent && strings.HasPrefix(resp.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", offset)):
		flags |= os.O_APPEND
	default:
		return errors.New("unexpected model response")
	}
	out, err := os.OpenFile(part, flags, 0600)
	if err != nil {
		return err
	}
	written := offset
	_, err = io.Copy(io.MultiWriter(out, progressWriter(func(n int) {
		idle.Reset(downloadIdleTimeout)
		written += int64(n)
		progress(min(written, f.size))
	})), io.LimitReader(resp.Body, f.size-offset+1))
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	if written < f.size {
		return io.ErrUnexpectedEOF
	}
	if !f.valid(part) {
		_ = os.Remove(part)
		return errModelIntegrity
	}
	return os.Rename(part, path)
}

type progressWriter func(int)

func (p progressWriter) Write(b []byte) (int, error) {
	p(len(b))
	return len(b), nil
}

// CachedModel reports sizes for the settings page without loading the model.
// Translation still verifies every file against the pinned checksums.
func CachedModel() ModelProgress {
	state := ModelProgress{State: "idle"}
	dir, err := os.UserCacheDir()
	if err != nil {
		return state
	}
	dir = filepath.Join(dir, "WinKit", "models", "opus-mt-en-zh", modelRevision)
	for _, f := range modelFiles {
		state.Total += f.size
		path := filepath.Join(dir, f.name)
		if info, err := os.Stat(path); err == nil && info.Size() == f.size {
			state.Done += f.size
			continue
		}
		if info, err := os.Stat(path + ".part"); err == nil && info.Size() <= f.size {
			state.Done += info.Size()
		}
		state.State = "partial"
	}
	if state.State == "idle" {
		state.State = "cached"
	} else if state.Done == 0 {
		state.State = "idle"
	}
	return state
}
