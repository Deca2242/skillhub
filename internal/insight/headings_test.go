package insight

import (
	"slices"
	"testing"
)

func TestHeadings(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []string
	}{
		{"empty", "", nil},
		{"h1 and h2 in order", "# One\n\ntext\n\n## Two\n\n# Three\n", []string{"One", "Two", "Three"}},
		{"h3 and deeper do not count", "# One\n### Three\n#### Four\n## Two\n", []string{"One", "Two"}},
		{"without a space it is not a title", "#hashtag\n##also not\n# Real\n", []string{"Real"}},
		{"title text is trimmed", "#   Spaced out   \n##\tTabbed\t\n", []string{"Spaced out", "Tabbed"}},
		{"closing hashes are removed", "## Title ##\n# Other #\n", []string{"Title", "Other"}},
		{"a hash glued to the text stays", "# Learn C#\n## F# basics\n", []string{"Learn C#", "F# basics"}},
		{"empty titles are skipped", "#\n## \n# ##\n# Real\n", []string{"Real"}},
		{"frontmatter is skipped", "---\nname: x\ndescription: d\n# not a title\n---\n# Real\n", []string{"Real"}},
		{"unclosed frontmatter is not frontmatter", "---\nname: x\n# Real\n", []string{"Real"}},
		{"hashes inside fenced code are skipped", "# One\n```bash\n# comment\n## also comment\n```\n## Two\n", []string{"One", "Two"}},
		{"an unclosed fence hides the rest", "# One\n```\n# hidden\n", []string{"One"}},
		{"indented fence", "# One\n  ```\n# hidden\n  ```\n# Two\n", []string{"One", "Two"}},
		{"CRLF line endings", "---\r\nname: x\r\n---\r\n# One\r\n\r\n```\r\n# code\r\n```\r\n## Two\r\n", []string{"One", "Two"}},
		{"up to three spaces of indent", "   # Indented\n", []string{"Indented"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Headings(tc.body); !slices.Equal(got, tc.want) {
				t.Errorf("Headings = %q, want %q", got, tc.want)
			}
		})
	}
}

// Purpose and Headings read the same markdown structure: what Headings
// treats as code or frontmatter, the Purpose fallback must not read either.
func TestPurposeFallbackSharesHeadingsRecognition(t *testing.T) {
	body := "---\r\ndescription: nope\r\n---\r\n# Title\r\n```\r\ntext in code\r\n```\r\nReal paragraph. More.\r\n"
	if got, want := Purpose("", body), "Real paragraph."; got != want {
		t.Errorf("Purpose = %q, want %q", got, want)
	}
	if got := Headings(body); !slices.Equal(got, []string{"Title"}) {
		t.Errorf("Headings = %q", got)
	}
}
