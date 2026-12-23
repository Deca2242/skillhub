package app_test

import (
	"slices"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

func TestFindSimilarFiltersByCommonAgentsAndStableOrder(t *testing.T) {
	desc := "Automate PostgreSQL schema migrations, rollback safety checks, query indexing reviews, and production database backup verification."
	skills := []domain.Skill{
		{ID: "lock:db-one", Name: "db-one", Description: desc, SkillMDRunes: 500},
		{ID: "lock:db-two", Name: "db-two", Description: desc, SkillMDRunes: 500},
		{ID: "lock:db-disjoint", Name: "db-disjoint", Description: desc, SkillMDRunes: 500},
		{ID: "lock:db-indet", Name: "db-indet", Description: desc, SkillMDRunes: 500},
	}
	sightings := map[string][]app.Sighting{
		"lock:db-one": {
			{Harness: "codex", Kind: app.SightingDirect, Entry: "/h/.agents/skills/db-one"},
			{Harness: "claude-code", Kind: app.SightingViaLink, Entry: "/h/.claude/skills/db-one"},
		},
		"lock:db-two": {
			{Harness: "claude-code", Kind: app.SightingViaLink, Entry: "/h/.claude/skills/db-two"},
			{Harness: "codex", Kind: app.SightingDirect, Entry: "/h/.agents/skills/db-two"},
		},
		"lock:db-disjoint": {
			{Harness: "opencode", Kind: app.SightingDirect, Entry: "/h/.opencode/skills/db-disjoint"},
		},
		"lock:db-indet": {
			{Harness: "claude-code", Kind: app.SightingIndeterminate, Entry: "/h/.claude/skills/db-indet"},
		},
	}

	got := app.FindSimilar(skills, sightings)
	if len(got) != 1 {
		t.Fatalf("FindSimilar = %+v, want exactly 1 pair (db-one, db-two)", got)
	}
	pair := got[0]
	if pair.A != "lock:db-one" || pair.B != "lock:db-two" {
		t.Errorf("pair = (%q, %q), want (lock:db-one, lock:db-two)", pair.A, pair.B)
	}
	if !slices.Equal(pair.Agents, []string{"claude-code", "codex"}) {
		t.Errorf("pair.Agents = %v, want [claude-code codex]", pair.Agents)
	}
	if len(pair.Shared) == 0 || pair.Score <= 0 {
		t.Errorf("pair missing explanation: %+v", pair)
	}

	// Reversed input order produces identical output.
	rev := slices.Clone(skills)
	slices.Reverse(rev)
	gotRev := app.FindSimilar(rev, sightings)
	if !slices.EqualFunc(got, gotRev, func(x, y app.SimilarPair) bool {
		return x.A == y.A && x.B == y.B && x.Score == y.Score &&
			slices.Equal(x.Shared, y.Shared) && slices.Equal(x.Agents, y.Agents)
	}) {
		t.Errorf("order changed result:\n got: %+v\n rev: %+v", got, gotRev)
	}

	// Empty sightings yields no pairs (cannot prove any agent sees both).
	if empty := app.FindSimilar(skills, nil); len(empty) != 0 {
		t.Errorf("FindSimilar with nil sightings = %+v, want empty", empty)
	}
}

func TestLoadDashboardSimilarExcludesIgnoredAndKeepsHomeUnchanged(t *testing.T) {
	m := newMachine(t)
	desc := "Automate PostgreSQL schema migrations, rollback safety checks, query indexing reviews, and production database backup verification."
	m.h.WriteFile(".agents/skills/pg-audit/SKILL.md", "---\nname: pg-audit\ndescription: "+desc+"\n---\n# Body\n")
	m.h.WriteFile(".agents/skills/pg-check/SKILL.md", "---\nname: pg-check\ndescription: "+desc+"\n---\n# Body\n")
	m.h.WriteFile(".agents/skills/pg-ignored/SKILL.md", "---\nname: pg-ignored\ndescription: "+desc+"\n---\n# Body\n")
	m.h.WriteFile(".claude/skills/pg-only-claude/SKILL.md", "---\nname: pg-only-claude\ndescription: "+desc+"\n---\n# Body\n")
	m.h.WriteFile(".kiro/skills/pg-only-kiro/SKILL.md", "---\nname: pg-only-kiro\ndescription: "+desc+"\n---\n# Body\n")
	m.h.Symlink(".claude/skills/pg-audit", "../../.agents/skills/pg-audit")
	m.h.Symlink(".claude/skills/pg-check", "../../.agents/skills/pg-check")
	m.h.Symlink(".claude/skills/pg-ignored", "../../.agents/skills/pg-ignored")

	_, err := m.app.SetSetting(app.KeyIgnore, "pg-ignored", false)
	must(t, err)
	before := m.hash()

	snap, err := m.app.LoadDashboard(bg)
	must(t, err)

	if m.hash() != before {
		t.Fatal("LoadDashboard wrote something")
	}

	// pg-audit and pg-check share claude-code and codex; pg-ignored must not appear.
	var foundAuditCheck bool
	for _, p := range snap.Similar {
		if p.A == "dir:.agents/skills/pg-ignored" || p.B == "dir:.agents/skills/pg-ignored" ||
			p.A == "lock:pg-ignored" || p.B == "lock:pg-ignored" {
			t.Errorf("ignored skill appeared in Similar: %+v", p)
		}
		if (p.A == "dir:.agents/skills/pg-audit" && p.B == "dir:.agents/skills/pg-check") ||
			(p.A == "dir:.agents/skills/pg-check" && p.B == "dir:.agents/skills/pg-audit") {
			foundAuditCheck = true
			if !slices.Contains(p.Agents, "claude-code") || !slices.Contains(p.Agents, "codex") {
				t.Errorf("pg-audit/pg-check common agents = %v, want claude-code and codex", p.Agents)
			}
			if !slices.IsSorted(p.Agents) {
				t.Errorf("pg-audit/pg-check Agents not sorted: %v", p.Agents)
			}
		}
		if (p.A == "dir:.claude/skills/pg-only-claude" && p.B == "dir:.agents/skills/pg-audit") ||
			(p.B == "dir:.claude/skills/pg-only-claude" && p.A == "dir:.agents/skills/pg-audit") {
			if slices.Contains(p.Agents, "codex") {
				t.Errorf("codex should not be common for pg-only-claude: %+v", p)
			}
		}
		if (p.A == "dir:.claude/skills/pg-only-claude" && p.B == "dir:.kiro/skills/pg-only-kiro") ||
			(p.B == "dir:.claude/skills/pg-only-claude" && p.A == "dir:.kiro/skills/pg-only-kiro") {
			t.Errorf("disjoint-agent pair appeared in Similar: %+v", p)
		}
	}
	if !foundAuditCheck {
		t.Errorf("Similar missing expected pair (pg-audit, pg-check): %+v", snap.Similar)
	}
}
