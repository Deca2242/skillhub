package insight

import (
	"strings"
	"unicode/utf8"
)

// MaxExcerptBytes caps the excerpt the AI summary sends: 4 KiB of UTF-8.
const MaxExcerptBytes = 4096

// Excerpt is all the AI summary sends about a skill (docs/design-v3.md
// section 8): its name, the description of its frontmatter, the titles of its
// SKILL.md and the first readable paragraph of its body (not the frontmatter,
// a title or a code block), in that order, cut at MaxExcerptBytes without
// splitting a rune. Nothing else of the body goes.
func Excerpt(name, description string, headings []string, body string) string {
	lines := []string{"name: " + oneLine(name)}
	if d := oneLine(description); d != "" {
		lines = append(lines, "description: "+d)
	}
	var titles []string
	for _, h := range headings {
		if h = oneLine(h); h != "" {
			titles = append(titles, "- "+h)
		}
	}
	if len(titles) > 0 {
		lines = append(lines, "headings:")
		lines = append(lines, titles...)
	}
	if p := oneLine(firstParagraph(body)); p != "" {
		lines = append(lines, "first paragraph: "+p)
	}
	return capUTF8(strings.Join(lines, "\n"), MaxExcerptBytes)
}

// oneLine joins the lines of s with single spaces.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// capUTF8 cuts s to at most limit bytes, at a rune boundary.
func capUTF8(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
