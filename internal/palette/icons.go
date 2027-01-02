package palette

import (
	"container/list"
	"encoding/base64"
	"github.com/egoist/mygo"
	"sync"
)

type iconEntry struct {
	path, uri string
	ready     chan struct{}
}
type iconCache struct {
	mu      sync.Mutex
	entries map[string]*list.Element
	recent  list.List
}

// GetIcon shares a single shell request between concurrent views. No cache
// lock is held during I/O or while waiting on the app's main thread.
func (e *Engine) GetIcon(path string) string {
	if path == "" {
		return ""
	}
	return e.icons.get(path, 512, func() string {
		data, err := mygo.Shell.FileIcon(path, 48)
		if err != nil || len(data) == 0 {
			return ""
		}
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
	})
}

func (c *iconCache) get(path string, limit int, load func() string) string {
	c.mu.Lock()
	if elem := c.entries[path]; elem != nil {
		c.recent.MoveToFront(elem)
		entry := elem.Value.(*iconEntry)
		c.mu.Unlock()
		<-entry.ready
		return entry.uri
	}
	if c.entries == nil {
		c.entries = make(map[string]*list.Element)
	}
	entry := &iconEntry{path: path, ready: make(chan struct{})}
	elem := c.recent.PushFront(entry)
	c.entries[path] = elem
	if c.recent.Len() > limit {
		last := c.recent.Back()
		delete(c.entries, last.Value.(*iconEntry).path)
		c.recent.Remove(last)
	}
	c.mu.Unlock()
	entry.uri = load()
	close(entry.ready)
	if entry.uri == "" {
		c.mu.Lock()
		if c.entries[path] == elem {
			delete(c.entries, path)
			c.recent.Remove(elem)
		}
		c.mu.Unlock()
	}
	return entry.uri
}
