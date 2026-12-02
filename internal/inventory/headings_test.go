package inventory_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

const skillWithTitles = "---\nname: titled\ndescription: Has titles\n---\n" +
	"# Titled\n\nIntro.\n\n```bash\n# a comment, not a title\n```\n\n" +
	"## Usage ##\n\n### Deep\n\n## Notes\n"

func headingsDeps(h *testsupport.Home) inventory.Deps {
	guard := h.Paths().Guard()
	return inventory.Deps{
		Paths:  h.Paths(),
		Agents: testAgents,
		Dirs:   fsadapter.NewScanner(guard),
		Files:  fsadapter.NewFileOps(guard),
		Lock:   fakes.NewSkillsLockStore(),
		Git:    fakes.NewGit(),
	}
}

func skillNamed(t *testing.T, skills []domain.Skill, name string) domain.Skill {
	t.Helper()
	for _, s := range skills {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("skill %q not in %d skills", name, len(skills))
	return domain.Skill{}
}

func TestScanFillsTheHeadingsOfTheSkillMD(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(".agents/skills/titled/SKILL.md", skillWithTitles)
	h.WriteFile(".agents/skills/plain/SKILL.md", "---\nname: plain\ndescription: No titles at all\n---\nJust text.\n")
	want := []string{"Titled", "Usage", "Notes"}

	skills, err := inventory.Scan(context.Background(), headingsDeps(h), nil)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if got := skillNamed(t, skills, "titled").Headings; !slices.Equal(got, want) {
		t.Errorf("Scan Headings = %q, want %q", got, want)
	}
	if got := skillNamed(t, skills, "plain").Headings; len(got) != 0 {
		t.Errorf("a SKILL.md without titles has Headings = %q", got)
	}

	res, err := inventory.ScanPartial(context.Background(), headingsDeps(h), nil)
	if err != nil {
		t.Fatalf("ScanPartial: %v", err)
	}
	if got := skillNamed(t, res.Skills, "titled").Headings; !slices.Equal(got, want) {
		t.Errorf("ScanPartial Headings = %q, want %q", got, want)
	}
}

// Headings feed the classifier only: they must not reach the JSON of scan.
func TestHeadingsStayOutOfTheJSON(t *testing.T) {
	h := testsupport.NewHome(t)
	h.WriteFile(".agents/skills/titled/SKILL.md", skillWithTitles)
	skills, err := inventory.Scan(context.Background(), headingsDeps(h), nil)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	s := skillNamed(t, skills, "titled")
	if len(s.Headings) == 0 {
		t.Fatal("the fixture should have headings")
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	for k := range keys {
		if strings.Contains(strings.ToLower(k), "heading") {
			t.Errorf("JSON has the key %q", k)
		}
	}
	if strings.Contains(string(raw), "Usage") || strings.Contains(string(raw), "Notes") {
		t.Errorf("JSON leaks the titles: %s", raw)
	}
}
