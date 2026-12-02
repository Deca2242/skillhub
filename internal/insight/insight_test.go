package insight

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type classifyCase struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	Description        string   `json:"description"`
	Headings           []string `json:"headings"`
	Synthetic          bool     `json:"synthetic"`
	ExpectThemes       []string `json:"expect_themes"`
	ExpectTechnologies []string `json:"expect_technologies"`
}

type purposeCase struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Body        string `json:"body"`
	Expect      string `json:"expect"`
}

func loadJSON(t *testing.T, path string, out any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
}

func loadClassify(t *testing.T) []classifyCase {
	var cases []classifyCase
	loadJSON(t, "testdata/classify_cases.json", &cases)
	if len(cases) == 0 {
		t.Fatal("no classify cases")
	}
	return cases
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func TestClassifyCases(t *testing.T) {
	for _, c := range loadClassify(t) {
		t.Run(c.ID, func(t *testing.T) {
			got := Classify(c.Name, c.Description, c.Headings)
			if !slices.Equal(got.Themes, c.ExpectThemes) {
				t.Errorf("themes = %v, want %v", got.Themes, c.ExpectThemes)
			}
			if !slices.Equal(nonNil(got.Technologies), nonNil(c.ExpectTechnologies)) {
				t.Errorf("technologies = %v, want %v", got.Technologies, c.ExpectTechnologies)
			}
		})
	}
}

func TestPurposeCases(t *testing.T) {
	var cases []purposeCase
	loadJSON(t, "testdata/purpose_cases.json", &cases)
	if len(cases) == 0 {
		t.Fatal("no purpose cases")
	}
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			if got := Purpose(c.Description, c.Body); got != c.Expect {
				t.Errorf("Purpose = %q, want %q", got, c.Expect)
			}
		})
	}
}

func TestSameInputSameOutput100Runs(t *testing.T) {
	var purposes []purposeCase
	loadJSON(t, "testdata/purpose_cases.json", &purposes)
	for _, c := range loadClassify(t) {
		first := Classify(c.Name, c.Description, c.Headings)
		for i := 0; i < 100; i++ {
			if got := Classify(c.Name, c.Description, c.Headings); !reflect.DeepEqual(got, first) {
				t.Fatalf("%s run %d: %+v differs from %+v", c.ID, i, got, first)
			}
		}
	}
	for _, c := range purposes {
		first := Purpose(c.Description, c.Body)
		for i := 0; i < 100; i++ {
			if got := Purpose(c.Description, c.Body); got != first {
				t.Fatalf("%s run %d: %q differs from %q", c.ID, i, got, first)
			}
		}
	}
}

func TestClassifyDoesNotMutateHeadings(t *testing.T) {
	h := []string{"Docker", "Kubernetes"}
	Classify("x", "", h)
	if !slices.Equal(h, []string{"Docker", "Kubernetes"}) {
		t.Errorf("headings mutated: %v", h)
	}
}

// TestAlgorithmValues pins the numbers of design 5.2 with keywords that
// belong to one theme each: name 2, description 1, headings 1, threshold 2,
// second theme at 60 %, at most two themes, ties by the order of 5.1.
func TestAlgorithmValues(t *testing.T) {
	tests := []struct {
		name     string
		nm, desc string
		heads    []string
		want     []string
	}{
		{"nothing gives other", "notes", "", nil, []string{"other"}},
		{"name is worth 2", "docker-x", "", nil, []string{"devops"}},
		{"description is worth 1 (below threshold)", "x", "docker", nil, []string{"other"}},
		{"headings are worth 1 (below threshold)", "x", "", []string{"docker"}, []string{"other"}},
		{"description plus headings reach 2", "x", "docker", []string{"docker"}, []string{"devops"}},
		{"two keywords in one field reach 2", "x", "docker kubernetes", nil, []string{"devops"}},
		{"repeated word counts once per field", "x", "docker docker docker", nil, []string{"other"}},
		{"repeated word in name counts 2 not 6", "docker-docker-docker", "tests tests", []string{"tests"}, []string{"testing", "devops"}},
		{"all headings are one field", "x", "", []string{"docker", "docker x", "docker y"}, []string{"other"}},
		{"tie goes to the table order", "x", "tests secrets", []string{"mocks", "authentication"}, []string{"testing", "security"}},
		{"never more than two themes", "ui-docker-sql", "", nil, []string{"design", "devops"}},
		{"60 percent exactly enters (3 of 5)", "testing-x", "tests tdd secrets vulnerability", []string{"coverage", "threat"}, []string{"testing", "security"}},
		{"just below 60 percent stays out (4 of 7)", "testing-x", "tests tdd mocks fixtures secrets vulnerability threat", []string{"coverage", "audit"}, []string{"testing"}},
		{"second theme needs 2 points", "docker-x", "tests", nil, []string{"devops"}},
		{"lowercase and any separator", "CI_CD/x", "", nil, []string{"devops"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Classify(tc.nm, tc.desc, tc.heads).Themes; !slices.Equal(got, tc.want) {
				t.Errorf("themes = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestThemesListFollowsDesign51(t *testing.T) {
	want := []string{"design", "architecture", "code-quality", "testing", "security", "docs-writing",
		"git-workflow", "devops", "data-ai", "media", "agent-tools", "research", "other"}
	var got []string
	for _, th := range Themes() {
		got = append(got, th.ID)
	}
	if !slices.Equal(got, want) {
		t.Errorf("Themes() = %v, want %v", got, want)
	}
}

// repetitive words that appear in the text of almost every skill carry no
// meaning about its topic and must never be keywords. The plural "skills" is
// the exception: it is kept in agent-tools so that skills about finding or
// creating skills land there (design 5.1); the singular is the boilerplate
// "This skill ...".
var repetitiveWords = []string{"skill", "agent", "agents", "use", "used", "using", "this", "when", "trigger",
	"triggers", "claude", "tool", "tools", "help", "helps", "user", "users", "the", "and", "for", "with", "that",
	"new", "create", "name", "description"}

func TestKeywordTable(t *testing.T) {
	if TableVersion() < 1 {
		t.Errorf("TableVersion = %d, want >= 1", TableVersion())
	}
	themeIDs := []string{}
	for _, e := range loadTable().Themes {
		themeIDs = append(themeIDs, e.ID)
	}
	var want []string
	for _, th := range Themes() {
		if th.ID != "other" {
			want = append(want, th.ID)
		}
	}
	if !slices.Equal(themeIDs, want) {
		t.Errorf("table themes = %v, want %v", themeIDs, want)
	}
	entries := append(slices.Clone(loadTable().Themes), loadTable().Technologies...)
	for _, e := range entries {
		seen := map[string]bool{}
		if len(e.Keywords) == 0 {
			t.Errorf("%s has no keywords", e.ID)
		}
		for _, k := range e.Keywords {
			if k != strings.ToLower(k) || len(words(k)) != 1 || words(k)[0] != k {
				t.Errorf("%s: keyword %q must be one lowercase word", e.ID, k)
			}
			if seen[k] {
				t.Errorf("%s: duplicate keyword %q", e.ID, k)
			}
			seen[k] = true
			if slices.Contains(repetitiveWords, k) {
				t.Errorf("%s: %q is a repetitive word, not a keyword", e.ID, k)
			}
		}
	}
}
