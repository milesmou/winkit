package palette

import (
	"strings"
	"unicode"

	"github.com/mozillazg/go-pinyin"
)

// Keep alternate readings per character instead of generating every combination
// for names containing several polyphonic characters.
type pinyinName [][]string

func indexPinyin(name string) pinyinName {
	if !strings.ContainsFunc(name, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		return nil
	}
	args := pinyin.NewArgs()
	args.Heteronym = true
	var parts pinyinName
	for _, r := range strings.ToLower(name) {
		switch {
		case unicode.Is(unicode.Han, r):
			if readings := pinyin.SinglePinyin(r, args); len(readings) > 0 {
				parts = append(parts, readings)
			}
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			// Retain Latin letters and numbers in names such as QQ音乐.
			parts = append(parts, []string{string(r)})
		}
	}
	return parts
}

func pinyinQuery(q string) string {
	q = strings.ReplaceAll(q, " ", "")
	q = strings.ReplaceAll(q, "'", "")
	for _, r := range q {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return ""
		}
	}
	return q
}

// Match only at syllable boundaries, so "xin" finds 微信 but "ein" does not.
// A partial final syllable is useful while the user is still typing.
func (name pinyinName) matches(q string, initials bool) bool {
	for _, readings := range name {
		consumed := 0
		for _, py := range readings {
			if initials {
				py = py[:1]
			}
			if strings.HasPrefix(py, q) {
				return true
			}
			if len(py) > consumed && strings.HasPrefix(q, py) {
				consumed = len(py)
			}
		}
		if consumed == 0 {
			return false
		}
		q = q[consumed:]
	}
	return false
}

func (name pinyinName) score(q string, literal int) int {
	if q == "" || literal == 0 || len(name) == 0 {
		return literal
	}
	for i := range name {
		score := 1
		if i > 0 {
			if len(q) == 1 {
				break
			}
			score = 2
		}
		if literal >= 0 && literal <= score {
			break
		}
		if name[i:].matches(q, false) || name[i:].matches(q, true) {
			return score
		}
	}
	return literal
}
