package insight

import (
	"strings"
	"unicode"
)

// bodyLine is one line of a SKILL.md after its frontmatter. code is true for
// the lines of a fenced code block, fences included.
type bodyLine struct {
	text string
	code bool
}

// bodyLines splits a SKILL.md into the lines after its frontmatter and marks
// the fenced code. It is the single place that recognises the frontmatter and
// the ``` fences, so Headings and the Purpose fallback cannot disagree. An
// unclosed frontmatter is not frontmatter; an unclosed fence runs to the end.
func bodyLines(src string) []bodyLine {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	start := 0
	if strings.TrimSpace(lines[0]) == "---" {
		for i := 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				start = i + 1
				break
			}
		}
	}
	out := make([]bodyLine, 0, len(lines)-start)
	fenced := false
	for _, l := range lines[start:] {
		if strings.HasPrefix(strings.TrimLeftFunc(l, unicode.IsSpace), "```") {
			fenced = !fenced
			out = append(out, bodyLine{l, true})
			continue
		}
		out = append(out, bodyLine{l, fenced})
	}
	return out
}

// Headings returns the "#" and "##" titles of a SKILL.md, in order. It skips
// the frontmatter and everything inside ``` code blocks; "###" and deeper are
// not titles. The text is trimmed of spaces and of closing hashes
// ("## Title ##" gives "Title"). A title with no text is skipped.
func Headings(src string) []string {
	var out []string
	for _, l := range bodyLines(src) {
		if l.code {
			continue
		}
		if title, ok := headingText(l.text); ok {
			out = append(out, title)
		}
	}
	return out
}

func headingText(line string) (string, bool) {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 { // four spaces is an indented code block
		return "", false
	}
	line = trimmed
	hashes := len(line) - len(strings.TrimLeft(line, "#"))
	if hashes < 1 || hashes > 2 {
		return "", false
	}
	rest := line[hashes:]
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return "", false
	}
	title := strings.TrimSpace(rest)
	// Closing hashes only count when set apart by a space.
	if trimmed := strings.TrimRight(title, "#"); trimmed != title {
		if trimmed == "" {
			title = ""
		} else if last := trimmed[len(trimmed)-1]; last == ' ' || last == '\t' {
			title = strings.TrimSpace(trimmed)
		}
	}
	return title, title != ""
}
