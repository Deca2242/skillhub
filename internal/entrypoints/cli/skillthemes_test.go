package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/insight"
)

// The skills by theme in the CLI (docs/design-v3.md 5.6, S2 and S3 of
// odd/tasks/beta-insights-plan.md): skills list --by-theme and --theme, and the
// new fields of skills show.

// themedSkills installs skills with descriptions like the real ones, so that
// their themes are known: a testing one, a security one and one with two themes.
func themedSkills(t *testing.T) *fixture {
	t.Helper()
	md := func(name, desc string) map[string]string {
		return map[string]string{"SKILL.md": "---\nname: " + name + "\ndescription: " + strconv.Quote(desc) + "\n---\n\n# " + name + "\n"}
	}
	f := newFixture(t)
	skills := map[string]string{
		"go-testing":     "Trigger: Go tests, go test coverage, Bubbletea teatest, golden files. Apply focused Go testing patterns.",
		"sec-audit":      "Audit security vulnerabilities, secrets and authentication flaws.",
		"sec-test-suite": "Write security tests and audit vulnerabilities with coverage.",
		"quiet":          "Zzz.",
	}
	files := map[string]map[string]string{}
	var names []string
	for name, desc := range skills {
		files[name] = md(name, desc)
		names = append(names, name)
	}
	slices.Sort(names)
	f.installLock(names, files)
	return f
}

// S3: skills show gives the themes, technologies and purpose line, with where
// they come from, as new fields; the text starts with what the skill is for.
func TestSkillsShowTellsThemesTechnologiesAndPurpose(t *testing.T) {
	f := themedSkills(t)

	j := decodeSkillShowInsight(t, f.ok("skills", "show", "go-testing", "--json").stdout)
	want := insight.Classify("go-testing", "Trigger: Go tests, go test coverage, Bubbletea teatest, golden files. Apply focused Go testing patterns.", []string{"go-testing"})
	if !slices.Equal(j.Themes, want.Themes) || !slices.Contains(j.Themes, "testing") {
		t.Errorf("themes = %v, want the rules' %v (with testing)", j.Themes, want.Themes)
	}
	if !slices.Contains(j.Technologies, "go") {
		t.Errorf("technologies = %v, want go among them", j.Technologies)
	}
	if j.Summary != "Go tests, go test coverage, Bubbletea teatest, golden files." || j.SummarySource != "rules" {
		t.Errorf("summary = %q (%q)", j.Summary, j.SummarySource)
	}

	out := f.ok("skills", "show", "go-testing").stdout
	for _, line := range []string{
		"Para qué sirve: Go tests, go test coverage, Bubbletea teatest, golden files.",
		"Tema: Pruebas",
		"Tecnologías: go",
		"Descripción: Trigger: Go tests,", // the original description is still shown
	} {
		if !strings.Contains(out, line) {
			t.Errorf("skills show lacks %q:\n%s", line, out)
		}
	}
	if strings.Index(out, "Para qué sirve:") > strings.Index(out, "Descripción:") {
		t.Errorf("the purpose does not come before the original description:\n%s", out)
	}
}

// The third-party purpose line is escaped in the text and raw in the JSON, as
// the description is.
func TestSkillsShowEscapesThePurposeInTextOnly(t *testing.T) {
	f := newFixture(t)
	f.installLock([]string{"bad"}, map[string]map[string]string{
		"bad": {"SKILL.md": "---\nname: bad\ndescription: \"Hola\\r\\u001b[2K\\u202emundo\"\n---\nbody\n"},
	})
	out := f.ok("skills", "show", "bad").stdout
	if !strings.Contains(out, "Para qué sirve: Hola"+hostileShown+"mundo") {
		t.Errorf("the purpose is not escaped in the text:\n%s", out)
	}
	assertNothingActs(t, "skills show", out)
	if j := decodeSkillShowInsight(t, f.ok("skills", "show", "bad", "--json").stdout); j.Summary != "Hola"+hostile+"mundo" {
		t.Errorf("summary = %q, want the raw text in the JSON", j.Summary)
	}
}

// A skill disabled through skillhub has no folder to read: it is classified by
// its name and has no summary field.
func TestSkillsShowOfADisabledSkillIsClassifiedByName(t *testing.T) {
	m := newMachine(t)
	m.approve("skills", "disable", "agent-browser")
	j := decodeSkillShowInsight(t, m.ok("skills", "show", "agent-browser", "--json").stdout)
	if len(j.Themes) == 0 || j.Summary != "" || j.SummarySource != "" && j.SummarySource != "rules" {
		t.Errorf("insight of a parked skill = %+v", j)
	}
	if j.SkillhubState != "disabled" {
		t.Errorf("skillhub_state = %q", j.SkillhubState)
	}
}

type skillShowInsightJSON struct {
	SkillhubState string   `json:"skillhub_state"`
	Themes        []string `json:"themes"`
	Technologies  []string `json:"technologies"`
	Summary       string   `json:"summary"`
	SummarySource string   `json:"summary_source"`
}

func decodeSkillShowInsight(t *testing.T, out string) skillShowInsightJSON {
	t.Helper()
	var j skillShowInsightJSON
	if err := json.Unmarshal([]byte(out), &j); err != nil {
		t.Fatalf("skills show --json: %v\n%s", err, out)
	}
	return j
}

// S2: the JSON of skills show keeps every field it had, unchanged: without the
// four new ones it is what the version before this unit printed (the files were
// made by running that version).
func TestSkillsShowJSONKeepsEveryPreviousField(t *testing.T) {
	m := newMachine(t)
	check := func(name, ref string) {
		t.Helper()
		var v map[string]any
		if err := json.Unmarshal([]byte(m.ok("skills", "show", ref, "--json").stdout), &v); err != nil {
			t.Fatal(err)
		}
		if _, ok := v["themes"]; !ok {
			t.Errorf("%s: no themes field", name)
		}
		for _, k := range []string{"themes", "technologies", "summary", "summary_source"} {
			delete(v, k)
		}
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join("testdata", "show-json-"+name+".golden"))
		if err != nil {
			t.Fatal(err)
		}
		if got := m.normalize(string(b)) + "\n"; got != string(want) {
			t.Errorf("%s: the previous fields changed:\n got: %s\nwant: %s", name, got, want)
		}
	}
	check("active", "agent-browser")
	check("off-by-hand", "accessibility")
	check("own-copy", "humanizer")
	m.approve("skills", "disable", "agent-browser")
	check("parked", "agent-browser")
	m.ok("settings", "set", "ignore", "archify")
	check("ignored", "archify")
}

var listHeader = regexp.MustCompile(`^(\S.*) \((\d+)\)$`)

// listGroups reads the output of skills list --by-theme: a header per theme and
// the skills under it, indented.
func listGroups(out string) (labels []string, skills map[string][]string) {
	skills = map[string][]string{}
	var cur string
	for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if h := listHeader.FindStringSubmatch(l); h != nil {
			cur = h[1]
			labels = append(labels, cur)
			continue
		}
		if f := strings.Fields(l); len(f) > 0 && strings.HasPrefix(l, "  ") {
			skills[cur] = append(skills[cur], f[0])
		}
	}
	return labels, skills
}

// skills list tells every skill with what it is for.
func TestSkillsListTellsEverySkillAndWhatItIsFor(t *testing.T) {
	f := themedSkills(t)
	out := f.ok("skills", "list").stdout
	for _, want := range []string{"go-testing", "Go tests, go test coverage, Bubbletea teatest, golden files.", "sec-audit", "quiet", "Zzz."} {
		if !strings.Contains(out, want) {
			t.Errorf("skills list lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Trigger:") {
		t.Errorf("skills list shows the agent-directed prefix:\n%s", out)
	}
	assertNothingActs(t, "skills list", out)
}

// S2: --by-theme groups the skills under their themes, the themes with more
// skills first, Otra last, a skill with two themes under both.
func TestSkillsListByThemeGroupsAsTheTUIDoes(t *testing.T) {
	f := themedSkills(t)
	if r := insight.Classify("sec-test-suite", "Write security tests and audit vulnerabilities with coverage.", []string{"sec-test-suite"}); len(r.Themes) != 2 {
		t.Fatalf("the fixture skill sec-test-suite has themes %v, want two", r.Themes)
	}
	out := f.ok("skills", "list", "--by-theme").stdout
	labels, skills := listGroups(out)
	if len(labels) < 3 {
		t.Fatalf("skills list --by-theme shows %v:\n%s", labels, out)
	}
	if labels[len(labels)-1] != text.ThemeLabel(insight.ThemeOther) {
		t.Errorf("Otra is not last: %v", labels)
	}
	var under []string
	for label, names := range skills {
		if slices.Contains(names, "sec-test-suite") {
			under = append(under, label)
		}
	}
	if len(under) != 2 {
		t.Errorf("sec-test-suite is under %v, want two themes:\n%s", under, out)
	}
	if !slices.Contains(skills["Pruebas"], "go-testing") || !slices.Contains(skills[text.ThemeLabel(insight.ThemeOther)], "quiet") {
		t.Errorf("go-testing or quiet is not where it belongs:\n%s", out)
	}
	// The count of a header is the number of skills listed under it, and bigger
	// themes come first.
	counts := regexp.MustCompile(`(?m)^\S.* \((\d+)\)$`).FindAllStringSubmatch(out, -1)
	prev := 1 << 30
	for i, c := range counts {
		n := 0
		for _, x := range []byte(c[1]) {
			n = n*10 + int(x-'0')
		}
		if n != len(skills[labels[i]]) {
			t.Errorf("%s says %d and lists %d", labels[i], n, len(skills[labels[i]]))
		}
		if labels[i] != text.ThemeLabel(insight.ThemeOther) && n > prev {
			t.Errorf("%s (%d) comes after a smaller theme", labels[i], n)
		}
		prev = n
	}
}

// --theme keeps the skills of one theme, with or without --by-theme; an unknown
// id fails and lists the valid ones.
func TestSkillsListThemeFilterAndUnknownTheme(t *testing.T) {
	f := themedSkills(t)
	out := f.ok("skills", "list", "--theme", "security").stdout
	if !strings.Contains(out, "sec-audit") || !strings.Contains(out, "sec-test-suite") || strings.Contains(out, "go-testing") || strings.Contains(out, "quiet") {
		t.Errorf("--theme security:\n%s", out)
	}
	grouped := f.ok("skills", "list", "--by-theme", "--theme", "security").stdout
	labels, _ := listGroups(grouped)
	if !slices.Equal(labels, []string{text.ThemeLabel("security")}) {
		t.Errorf("--by-theme --theme security shows %v:\n%s", labels, grouped)
	}

	r := f.run(nil, "skills", "list", "--theme", "no-existe")
	if r.code != 2 {
		t.Errorf("exit = %d, want 2", r.code)
	}
	for _, id := range []string{"design", "security", "testing", "other", "no-existe"} {
		if !strings.Contains(r.stderr, id) {
			t.Errorf("the error does not mention %q:\n%s", id, r.stderr)
		}
	}
	if r.stdout != "" {
		t.Errorf("an unknown theme printed %q", r.stdout)
	}
}

func TestSkillsListHelpDocumentsItsFlags(t *testing.T) {
	f := newFixture(t)
	help := f.ok("skills", "list", "--help").stdout
	for _, want := range []string{"--by-theme", "--theme"} {
		if !strings.Contains(help, want) {
			t.Errorf("skills list --help lacks %q:\n%s", want, help)
		}
	}
	if !strings.Contains(f.ok("skills", "--help").stdout, "list") {
		t.Error("skills --help does not list list")
	}
}

// scan --json does not change: the skills it prints are the same as before the
// themes (the file was made by running that version).
func TestScanJSONIsUnchangedByThemes(t *testing.T) {
	m := newMachine(t)
	got := m.normalize(m.ok("scan", "--json").stdout)
	want, err := os.ReadFile(filepath.Join("testdata", "scan-json.golden"))
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("scan --json changed:\n got: %.600s\nwant: %.600s", got, want)
	}
}
