// Package community implements the conservative subset of PopKiller's v1
// community feed used by WinKit. Rules are data only.
package community

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"winkit/internal/config"
)

// https://github.com/lmg325586/PopKiller (see resources/PopKiller-LICENSE.txt).
//
//go:embed community_rules.json
var bundled []byte

type condition struct {
	Field   string `json:"field"`
	Mode    string `json:"mode"`
	Pattern string `json:"pattern"`
}

type entry struct {
	condition
	List       string      `json:"list"`
	Comment    string      `json:"comment"`
	Conditions []condition `json:"conditions"`
}

type Rules struct {
	allow, block [][]condition
	titles       []condition
}

var errInvalid = errors.New("社区规则格式不兼容")

func parse(data []byte) (*Rules, error) {
	var feed struct {
		Version int     `json:"version"`
		Rules   []entry `json:"rules"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if !utf8.Valid(data) || dec.Decode(&feed) != nil || dec.Decode(new(any)) != io.EOF || feed.Version != 1 || len(feed.Rules) > 2048 {
		return nil, errInvalid
	}
	var out Rules
	for _, r := range feed.Rules {
		if r.List != "B" && r.List != "W" {
			return nil, errInvalid
		}
		group := r.Conditions
		if group == nil {
			group = []condition{r.condition}
		} else if r.condition != (condition{}) || len(group) == 0 || len(group) > 8 {
			return nil, errInvalid
		}
		hasExe, skip := false, false
		for i := range group {
			c := &group[i]
			if c.Field != "exe" && c.Field != "class" && c.Field != "title" {
				return nil, errInvalid
			}
			// Never approximate a heuristic or silently drop part of an AND.
			if c.Mode == "random" && c.Field == "class" && r.List == "B" {
				skip = true
				continue
			}
			if (c.Mode != "contains" && c.Mode != "exact") || strings.TrimSpace(c.Pattern) == "" || len(c.Pattern) > 512 {
				return nil, errInvalid
			}
			c.Pattern = strings.ToLower(c.Pattern)
			if c.Field == "exe" {
				if hasExe && r.List == "B" {
					skip = true
				}
				hasExe = true
				if r.List == "B" {
					if !strings.HasSuffix(c.Pattern, ".exe") || len(c.Pattern) <= 4 || strings.ContainsAny(c.Pattern, `\/:*?"<>|`) {
						skip = true
					}
					c.Mode = "exact"
				}
			}
		}
		switch {
		case skip:
			continue
		case r.List == "W":
			out.allow = append(out.allow, group)
		case hasExe:
			out.block = append(out.block, group)
		case len(group) == 1 && group[0].Field == "title":
			out.titles = append(out.titles, group[0])
		}
	}
	if len(out.allow) == 0 || len(out.block) == 0 {
		return nil, errInvalid
	}
	return &out, nil
}

func (c condition) matches(value string) bool {
	return value == c.Pattern || c.Mode == "contains" && strings.Contains(value, c.Pattern)
}

func matches(group []condition, fields map[string]string) bool {
	for _, c := range group {
		if !c.matches(fields[c.Field]) {
			return false
		}
	}
	return true
}

// Match is called only for safe, non-modal popups, after manual rules.
// Title keywords may corroborate a known executable, never identify one.
func (r *Rules) Match(w config.PopupRule, bottomCorner bool) bool {
	fields := map[string]string{"exe": strings.ToLower(filepath.Base(w.Path)), "class": strings.ToLower(w.Class), "title": strings.ToLower(w.Title)}
	for _, g := range r.allow {
		if matches(g, fields) {
			return false
		}
	}
	for _, g := range r.block {
		if !matches(g, fields) {
			continue
		}
		if len(g) > 1 {
			return true
		}
		if w.Width > 640 || w.Height > 480 {
			continue
		}
		if bottomCorner {
			return true
		}
		for _, t := range r.titles {
			if t.matches(fields["title"]) {
				return true
			}
		}
	}
	return false
}
