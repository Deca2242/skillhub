package insight

import (
	"regexp"
	"strings"
	"unicode"
)

// NoDescription is the line for a skill with nothing to say about itself.
const NoDescription = "Sin descripción."

// maxPurposeRunes is the limit of the line, counting the closing ellipsis.
const maxPurposeRunes = 120

// agentPrefix matches, at the start, the wording aimed at the agent. It is
// removed once, as whole words, ignoring case.
var agentPrefix = regexp.MustCompile(`(?i)^\s*(?:triggers?\s*:|use\s+this\s+skill\s+when\b|use\s+this\s+when\b|use\s+when\b|always\s+active\s*[—:\-])\s*`)

// Purpose is the «para qué sirve» line (design 5.3): the description without
// the agent-directed prefix, cut at the first sentence and trimmed to 120
// runes at a word boundary ending in …. With no description it uses the first
// readable paragraph of body, the SKILL.md text; with neither it returns
// NoDescription. The result is third-party text: show it through text.Safe.
func Purpose(description, body string) string {
	text := strings.TrimSpace(description)
	if text == "" {
		text = firstParagraph(body)
	}
	if text = cleanLine(text); text == "" {
		return NoDescription
	}
	return text
}

func cleanLine(text string) string {
	text = agentPrefix.ReplaceAllString(strings.TrimSpace(text), "")
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = text[:i]
	}
	if i := strings.Index(text, ". "); i >= 0 {
		text = text[:i+1]
	}
	text = strings.TrimSpace(text)

	runes := []rune(text)
	if len(runes) <= maxPurposeRunes {
		return text
	}
	head := runes[:maxPurposeRunes-1]
	if !unicode.IsSpace(runes[maxPurposeRunes-1]) {
		// The cut falls inside a word: go back to the previous space.
		if i := lastSpace(head); i > 0 {
			head = head[:i]
		}
	}
	return strings.TrimRightFunc(string(head), unicode.IsSpace) + "…"
}

func lastSpace(runes []rune) int {
	for i := len(runes) - 1; i >= 0; i-- {
		if unicode.IsSpace(runes[i]) {
			return i
		}
	}
	return -1
}

// firstParagraph returns the first paragraph of a SKILL.md that is not the
// frontmatter, a heading or a fenced code block, with its lines joined by
// spaces.
func firstParagraph(body string) string {
	var para []string
	for _, l := range bodyLines(body) {
		trimmed := strings.TrimSpace(l.text)
		switch {
		case l.code, trimmed == "", strings.HasPrefix(trimmed, "#"):
			if len(para) > 0 {
				return strings.Join(para, " ")
			}
		default:
			para = append(para, trimmed)
		}
	}
	return strings.Join(para, " ")
}
