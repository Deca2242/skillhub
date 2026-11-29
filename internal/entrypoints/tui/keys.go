package tui

import (
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// The keys of the TUI are lower case letters (L79). A capital letter does
// what its lower case does, in case Caps Lock is on, and is never shown.
// Only the keys that act are folded: the text typed in a filter or a
// prompt reaches its input as it was typed.

// keySkillDocument opens the read-only local SKILL.md document view.
const keySkillDocument = "v"

// keyCompareSkills opens the read-only homonym skill comparison view.
const keyCompareSkills = "m"

// keyOf is the key msg names, with a single capital letter folded to its
// lower case.
func keyOf(msg tea.KeyPressMsg) string {
	s := msg.String()
	r, size := utf8.DecodeRuneInString(s)
	if size == len(s) && unicode.IsUpper(r) {
		return string(unicode.ToLower(r))
	}
	return s
}

// listCursor tracks a list's selected row index and page height without
// allocating a table.Model. Half-page keys (d, u) and g/G are intentionally
// left unbound because d disables a skill, u undoes, and g filters by agent.
type listCursor struct {
	cursor int
	len    int
	height int
}

func newListCursor() listCursor {
	return listCursor{height: 12}
}

func (l *listCursor) Cursor() int { return l.cursor }

func (l *listCursor) SetLen(n int) {
	l.len = max(0, n)
	if l.len == 0 {
		l.cursor = 0
		return
	}
	l.cursor = min(max(0, l.cursor), l.len-1)
}

func (l *listCursor) SetCursor(n int) {
	if l.len == 0 {
		l.cursor = 0
		return
	}
	l.cursor = min(max(0, n), l.len-1)
}

func (l *listCursor) SetHeight(h int) {
	l.height = max(1, h)
}

func (l *listCursor) HandleKey(k string) bool {
	if l.len == 0 {
		return false
	}
	page := max(1, l.height)
	switch k {
	case "up":
		l.cursor = max(0, l.cursor-1)
	case "down":
		l.cursor = min(l.len-1, l.cursor+1)
	case "pgup":
		l.cursor = max(0, l.cursor-page)
	case "pgdown":
		l.cursor = min(l.len-1, l.cursor+page)
	case "home":
		l.cursor = 0
	case "end":
		l.cursor = l.len - 1
	default:
		return false
	}
	return true
}
