package community

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	origin    = "https://raw.githubusercontent.com/lmg325586/PopKiller/master/"
	maxSize   = 512 << 10
	cacheFile = "popkiller-cache.json"
)

var sources = []string{
	origin,
	"https://cdn.jsdmirror.com/gh/lmg325586/PopKiller@master/",
	"https://gh-proxy.com/" + origin,
}

// No cookies, user settings, window data or arbitrary redirect destinations.
var client = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type Snapshot struct {
	Rules   *Rules    `json:"-"`
	Checked time.Time `json:"checked"`
	Digest  string    `json:"sha256"`
	Data    []byte    `json:"data"`
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func readLimited(r io.Reader, n int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, n+1))
	if err != nil || int64(len(b)) > n {
		return nil, errInvalid
	}
	return b, nil
}

func Load(dir string) Snapshot {
	if f, err := os.Open(filepath.Join(dir, cacheFile)); err == nil {
		defer f.Close()
		raw, err := readLimited(f, 2*maxSize)
		var s Snapshot
		if err == nil && json.Unmarshal(raw, &s) == nil && len(s.Data) <= maxSize && digest(s.Data) == s.Digest && !s.Checked.After(time.Now()) {
			if s.Rules, err = parse(s.Data); err == nil {
				return s
			}
		}
	}
	rules, err := parse(bundled)
	if err != nil {
		panic("invalid embedded PopKiller rules")
	}
	return Snapshot{Rules: rules, Data: bundled, Digest: digest(bundled)}
}

func (s Snapshot) Save(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".popkiller-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(s)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, cacheFile))
}

func fetch(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return readLimited(resp.Body, limit)
}

func checksum(ctx context.Context, src string) string {
	b, err := fetch(ctx, src+"community_rules_sha256", 128)
	if err != nil {
		return ""
	}
	sum, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "SHA256:")
	if _, err := hex.DecodeString(sum); !ok || err != nil || len(sum) != sha256.Size*2 {
		return ""
	}
	return strings.ToLower(sum)
}

func (s Snapshot) Refresh(ctx context.Context) (Snapshot, error) {
	return s.refresh(ctx, sources)
}

// Prefer the upstream digest. When GitHub is unreachable, require agreement
// between both mirror operators before trusting a download from either.
func (s Snapshot) refresh(ctx context.Context, urls []string) (Snapshot, error) {
	want := checksum(ctx, urls[0])
	if want == "" {
		urls = urls[1:]
		want = checksum(ctx, urls[0])
		if want == "" || want != checksum(ctx, urls[1]) || (want == digest(bundled) && s.Digest != want) {
			return s, errors.New("无法核实社区规则版本")
		}
	}
	if want != s.Digest {
		for _, url := range urls {
			data, err := fetch(ctx, url+"community_rules.json", maxSize)
			if err != nil || digest(data) != want {
				continue
			}
			rules, err := parse(data)
			if err != nil {
				return s, err
			}
			s = Snapshot{Rules: rules, Digest: want, Data: data}
			break
		}
		if s.Digest != want {
			return s, errors.New("规则下载或校验失败")
		}
	}
	s.Checked = time.Now()
	return s, nil
}
