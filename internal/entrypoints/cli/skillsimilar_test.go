package cli_test

import (
	"encoding/json"
	"strings"
	"testing"
)

type similarJSON struct {
	Incomplete *bool `json:"incomplete"`
	Pairs      []struct {
		A      similarSkillJSON `json:"a"`
		B      similarSkillJSON `json:"b"`
		Score  float64          `json:"score"`
		Shared []string         `json:"shared"`
		Agents []struct {
			Agent     string `json:"agent"`
			AgentName string `json:"agent_name"`
		} `json:"agents"`
	} `json:"pairs"`
}

type similarSkillJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func addFillers(t *testing.T, f *fixture) {
	t.Helper()
	addSkill(t, f, "cooking", "cooking", "Recipes for soups, breads and desserts", "b")
	addSkill(t, f, "taxes", "taxes", "Prepare annual income declarations and receipts", "b")
	addSkill(t, f, "garden", "garden", "Watering schedules for tomatoes and roses", "b")
}

const helmA = "Deploy kubernetes clusters with helm charts and rollouts"
const helmB = "Manage helm charts rollouts for kubernetes clusters"

func TestSkillsSimilar(t *testing.T) {
	f := newFixture(t)
	addFillers(t, f)
	addSkill(t, f, "deployer", "deployer", helmA, "b")
	addSkill(t, f, "ev\x1bil\u202e"+strings.Repeat("x", 90), "evil", helmB, "b")

	es := f.ok("skills", "similar").stdout
	for _, want := range []string{"Skills parecidas (1)", "deployer", "Motivo: ambas hablan de", "helm", "Claude Code", "no se propone quitar ninguna"} {
		if !strings.Contains(es, want) {
			t.Errorf("missing %q:\n%s", want, es)
		}
	}
	assertNoControls(t, es)
	assertFits(t, es)

	raw := f.ok("skills", "similar", "--json").stdout
	var doc similarJSON
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	if doc.Incomplete == nil || len(doc.Pairs) != 1 {
		t.Fatalf("unexpected document:\n%s", raw)
	}
	p := doc.Pairs[0]
	if p.A.ID == "" || p.B.ID == "" || p.Score <= 0 || len(p.Shared) != 3 || len(p.Agents) == 0 ||
		p.Agents[0].Agent != "claude-code" || p.Agents[0].AgentName != "Claude Code" {
		t.Errorf("pair: %+v\n%s", p, raw)
	}

	useEnglish(t)
	en := f.ok("skills", "similar").stdout
	for _, want := range []string{"Similar skills (1)", "Reason: both are about", "Seen by", "nothing is proposed for removal"} {
		if !strings.Contains(en, want) {
			t.Errorf("missing %q:\n%s", want, en)
		}
	}
	assertFits(t, en)
}

func TestSkillsSimilarNone(t *testing.T) {
	f := newFixture(t)
	out := f.ok("skills", "similar").stdout
	if out != "No se encontraron skills parecidas.\n" {
		t.Errorf("no skills: %q", out)
	}
	raw := f.ok("skills", "similar", "--json").stdout
	if !strings.Contains(raw, `"pairs": []`) {
		t.Errorf("pairs must be an empty list:\n%s", raw)
	}
	useEnglish(t)
	if got := f.ok("skills", "similar").stdout; got != "No similar skills found.\n" {
		t.Errorf("english: %q", got)
	}
}
