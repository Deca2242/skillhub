package insight_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Deca2242/skillhub/internal/insight"
)

// Excerpt is what the AI summary sends about a skill (docs/design-v3.md
// section 8): the name, the description, the titles and the first readable
// paragraph, never the rest of the body, at most 4 KiB of UTF-8.
func TestExcerptHasOnlyTheFourCategories(t *testing.T) {
	body := "---\nname: go-testing\ndescription: x\n---\n\n# Go testing\n\n```sh\nexport SECRET=1\n```\n\nWrite table tests.\nKeep them fast.\n\n## Golden files\n\nSecond paragraph stays home.\n"
	got := insight.Excerpt("go-testing", "Trigger: Go tests.", []string{"Go testing", "Golden files"}, body)
	want := "name: go-testing\ndescription: Trigger: Go tests.\nheadings:\n- Go testing\n- Golden files\nfirst paragraph: Write table tests. Keep them fast."
	if got != want {
		t.Errorf("Excerpt =\n%s\nwant\n%s", got, want)
	}
	for _, leak := range []string{"SECRET", "Second paragraph"} {
		if strings.Contains(got, leak) {
			t.Errorf("the excerpt has %q, which is not one of the four categories", leak)
		}
	}
}

// The total is capped at 4096 bytes without cutting a rune in two.
func TestExcerptIsCappedWithoutCuttingARune(t *testing.T) {
	desc := strings.Repeat("ñ", 3000) // 6000 bytes
	got := insight.Excerpt("x", desc, []string{"más títulos"}, "Párrafo.")
	if len(got) > insight.MaxExcerptBytes {
		t.Errorf("Excerpt has %d bytes, want at most %d", len(got), insight.MaxExcerptBytes)
	}
	if !utf8.ValidString(got) {
		t.Error("the cap cut a rune in two")
	}
	if !strings.HasPrefix(got, "name: x\ndescription: ñ") {
		t.Errorf("the cap dropped the name or the description: %.40q", got)
	}
	if got := insight.Excerpt("x", "", nil, ""); got != "name: x" {
		t.Errorf("Excerpt with nothing but a name = %q", got)
	}
}
