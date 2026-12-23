package app_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/insight"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

func TestSkillWeightGeneralRuleAndUnknown(t *testing.T) {
	unreadPath := filepath.FromSlash("/home/user/.agents/skills/unread-skill")
	secondaryUnread := filepath.FromSlash("/home/user/.codex/skills/ok-secondary")
	primaryOK := filepath.FromSlash("/home/user/.agents/skills/ok-secondary")
	longDesc := strings.Repeat("a", 2000)

	tests := []struct {
		name            string
		skill           domain.Skill
		unread          []app.ReadWarning
		wantAlwaysKnown bool
		wantFullKnown   bool
		wantAlways      int
		wantFull        int
	}{
		{
			name: "readable skill uses general rule without cap or invocation omission",
			skill: domain.Skill{
				ID:                 "lock:alpha",
				Name:               "alpha",
				Description:        longDesc,
				SkillMDRunes:       4000,
				ModelInvocationOff: true,
			},
			wantAlwaysKnown: true,
			wantFullKnown:   true,
			wantAlways:      insight.EstimateTokens(insight.AlwaysRunes(insight.RuleFor(""), "alpha", longDesc, "", true)),
			wantFull:        insight.EstimateTokens(4000),
		},
		{
			name: "readable skill without description still measures name and full file",
			skill: domain.Skill{
				ID:           "lock:nodesc",
				Name:         "nodesc",
				SkillMDRunes: 120,
			},
			wantAlwaysKnown: true,
			wantFullKnown:   true,
			wantAlways:      insight.EstimateTokens(len("nodesc")),
			wantFull:        insight.EstimateTokens(120),
		},
		{
			name: "zero runes is unknown never zero",
			skill: domain.Skill{
				ID:           "lock:ghost",
				Name:         "ghost",
				Description:  "ignored when unreadable",
				SkillMDRunes: 0,
			},
			wantAlwaysKnown: false,
			wantFullKnown:   false,
		},
		{
			name: "primary folder in unread is unknown",
			skill: domain.Skill{
				ID:           "lock:unread-skill",
				Name:         "unread-skill",
				Description:  "some text",
				SkillMDRunes: 300,
				Locations:    []domain.Location{{Path: unreadPath, Kind: domain.LocationReal}},
			},
			unread:          []app.ReadWarning{{Path: unreadPath, Cause: "permission denied"}},
			wantAlwaysKnown: false,
			wantFullKnown:   false,
		},
		{
			name: "primary SKILL.md in unread is unknown",
			skill: domain.Skill{
				ID:           "lock:unread-file",
				Name:         "unread-file",
				Description:  "some text",
				SkillMDRunes: 300,
				Locations:    []domain.Location{{Path: unreadPath, Kind: domain.LocationReal}},
			},
			unread:          []app.ReadWarning{{Path: filepath.Join(unreadPath, "SKILL.md"), Cause: "permission denied"}},
			wantAlwaysKnown: false,
			wantFullKnown:   false,
		},
		{
			name: "readable primary with secondary location under unread stays measured",
			skill: domain.Skill{
				ID:           "lock:ok-secondary",
				Name:         "ok-secondary",
				Description:  "readable description",
				SkillMDRunes: 400,
				Locations: []domain.Location{
					{Path: primaryOK, Kind: domain.LocationReal},
					{Path: secondaryUnread, Kind: domain.LocationReal},
				},
			},
			unread:          []app.ReadWarning{{Path: filepath.FromSlash("/home/user/.codex/skills"), Cause: "permission denied"}},
			wantAlwaysKnown: true,
			wantFullKnown:   true,
			wantAlways:      insight.EstimateTokens(insight.AlwaysRunes(insight.RuleFor(""), "ok-secondary", "readable description", "", false)),
			wantFull:        insight.EstimateTokens(400),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := app.ComputeWeights(app.WeightInput{
				Skills: []domain.Skill{tt.skill},
				Unread: tt.unread,
			})
			got, ok := w.Skills[tt.skill.ID]
			if !ok {
				t.Fatalf("missing SkillWeight for %s", tt.skill.ID)
			}
			if got.ID != tt.skill.ID {
				t.Errorf("ID = %q, want %q", got.ID, tt.skill.ID)
			}
			if got.AlwaysKnown != tt.wantAlwaysKnown || got.FullKnown != tt.wantFullKnown {
				t.Errorf("known = (always:%v, full:%v), want (always:%v, full:%v)",
					got.AlwaysKnown, got.FullKnown, tt.wantAlwaysKnown, tt.wantFullKnown)
			}
			if got.AlwaysTokens != tt.wantAlways || got.FullTokens != tt.wantFull {
				t.Errorf("tokens = (always:%d, full:%d), want (always:%d, full:%d)",
					got.AlwaysTokens, got.FullTokens, tt.wantAlways, tt.wantFull)
			}
		})
	}
}

func TestAgentWeightRules(t *testing.T) {
	profiles := []domain.AgentProfile{
		{ID: "claude-code", GlobalDir: ".claude/skills", ReadsUniversal: false},
		{ID: "codex", GlobalDir: ".codex/skills", ReadsUniversal: true},
		{ID: "gemini-cli", GlobalDir: ".gemini/skills", ReadsUniversal: true},
		{ID: "opencode", GlobalDir: ".config/opencode/skills", ReadsUniversal: true},
	}
	longDesc := strings.Repeat("d", 1800)

	t.Run("per-agent rules, confirmed flag and codex path", func(t *testing.T) {
		skills := []domain.Skill{
			{ID: "lock:off-skill", Name: "off-skill", Description: longDesc, SkillMDRunes: 2000, ModelInvocationOff: true},
			{ID: "lock:on-skill", Name: "on-skill", Description: "short desc", SkillMDRunes: 500},
		}
		codexOffPath := "/home/user/.agents/skills/off-skill"
		codexOnPath := "/home/user/.codex/skills/on-skill"
		sightings := map[string][]app.Sighting{
			"lock:off-skill": {
				{Harness: "claude-code", Kind: app.SightingViaLink, Entry: "/home/user/.claude/skills/off-skill"},
				{Harness: "codex", Kind: app.SightingDirect, Entry: codexOffPath},
				{Harness: "gemini-cli", Kind: app.SightingDirect, Entry: "/home/user/.agents/skills/off-skill"},
				{Harness: "opencode", Kind: app.SightingDirect, Entry: "/home/user/.agents/skills/off-skill"},
			},
			"lock:on-skill": {
				{Harness: "codex", Kind: app.SightingViaLink, Entry: codexOnPath},
			},
		}
		got := app.ComputeWeights(app.WeightInput{
			Skills:    skills,
			Sightings: sightings,
			Agents:    []string{"opencode", "gemini-cli", "codex", "claude-code"},
			Profiles:  profiles,
		})

		// Stable alphabetical order.
		wantOrder := []string{"claude-code", "codex", "gemini-cli", "opencode"}
		var gotOrder []string
		for _, a := range got.Agents {
			gotOrder = append(gotOrder, a.Agent)
		}
		if !slices.Equal(gotOrder, wantOrder) {
			t.Fatalf("agent order = %v, want %v", gotOrder, wantOrder)
		}

		byAgent := indexAgentWeights(got.Agents)

		// claude-code: confirmed, omits description when ModelInvocationOff is true.
		cc := byAgent["claude-code"]
		if !cc.ConfirmedRule || cc.Skills != 1 {
			t.Errorf("claude-code = %+v, want confirmed=true skills=1", cc)
		}
		wantCC := insight.EstimateTokens(insight.AlwaysRunes(insight.RuleFor("claude-code"), "off-skill", longDesc, "", true))
		if cc.AlwaysTokens != wantCC {
			t.Errorf("claude-code AlwaysTokens = %d, want %d", cc.AlwaysTokens, wantCC)
		}

		// codex: confirmed, counts name + the exact Entry path Codex sees.
		cx := byAgent["codex"]
		cxRule := insight.RuleFor("codex")
		wantCX := insight.EstimateTokens(
			insight.AlwaysRunes(cxRule, "off-skill", longDesc, codexOffPath, true) +
				insight.AlwaysRunes(cxRule, "on-skill", "short desc", codexOnPath, false),
		)
		if !cx.ConfirmedRule || cx.Skills != 2 || cx.AlwaysTokens != wantCX {
			t.Errorf("codex = %+v, want confirmed=true skills=2 tokens=%d", cx, wantCX)
		}

		// gemini-cli: confirmed, name + full description (no cap).
		gc := byAgent["gemini-cli"]
		wantGC := insight.EstimateTokens(insight.AlwaysRunes(insight.RuleFor("gemini-cli"), "off-skill", longDesc, "", true))
		if !gc.ConfirmedRule || gc.Skills != 1 || gc.AlwaysTokens != wantGC {
			t.Errorf("gemini-cli = %+v, want confirmed=true skills=1 tokens=%d", gc, wantGC)
		}

		// opencode: unconfirmed general rule.
		oc := byAgent["opencode"]
		wantOC := insight.EstimateTokens(insight.AlwaysRunes(insight.RuleFor("opencode"), "off-skill", longDesc, "", true))
		if oc.ConfirmedRule || oc.Skills != 1 || oc.AlwaysTokens != wantOC {
			t.Errorf("opencode = %+v, want confirmed=false skills=1 tokens=%d", oc, wantOC)
		}
	})

	t.Run("copy and link of one skill count once and prefer direct then link then copy", func(t *testing.T) {
		skills := []domain.Skill{
			{ID: "lock:dup", Name: "dup", Description: "desc", SkillMDRunes: 100},
		}
		linkPath := "/home/user/.codex/skills/dup-link"
		copyPath := "/home/user/.codex/skills/dup-copy"
		directPath := "/home/user/.agents/skills/dup"
		sightings := map[string][]app.Sighting{
			"lock:dup": {
				{Harness: "codex", Kind: app.SightingOwnCopy, Entry: copyPath},
				{Harness: "codex", Kind: app.SightingViaLink, Entry: linkPath},
				{Harness: "codex", Kind: app.SightingDirect, Entry: directPath},
			},
		}
		got := app.ComputeWeights(app.WeightInput{
			Skills:    skills,
			Sightings: sightings,
			Agents:    []string{"codex"},
			Profiles:  profiles,
		})
		cx := indexAgentWeights(got.Agents)["codex"]
		want := insight.EstimateTokens(insight.AlwaysRunes(insight.RuleFor("codex"), "dup", "desc", directPath, false))
		if cx.Skills != 1 || cx.Approximate || cx.AlwaysTokens != want {
			t.Errorf("codex = %+v, want skills=1 approx=false tokens=%d", cx, want)
		}
	})

	t.Run("distinct homonyms both count and mark total approximate", func(t *testing.T) {
		skills := []domain.Skill{
			{ID: "lock:deploy", Name: "deploy", Description: "first deploy skill", SkillMDRunes: 200},
			{ID: "dir:.claude/skills/deploy", Name: "deploy", Description: "second deploy skill", SkillMDRunes: 200},
		}
		sightings := map[string][]app.Sighting{
			"lock:deploy": {
				{Harness: "claude-code", Kind: app.SightingViaLink, Entry: "/home/user/.claude/skills/deploy"},
				{Harness: "gemini-cli", Kind: app.SightingDirect, Entry: "/home/user/.agents/skills/deploy"},
			},
			"dir:.claude/skills/deploy": {
				{Harness: "claude-code", Kind: app.SightingOwnCopy, Entry: "/home/user/.claude/skills/deploy-2"},
			},
		}
		got := app.ComputeWeights(app.WeightInput{
			Skills:    skills,
			Sightings: sightings,
			Agents:    []string{"claude-code", "gemini-cli"},
			Profiles:  profiles,
		})
		byAgent := indexAgentWeights(got.Agents)
		cc := byAgent["claude-code"]
		wantCC := insight.EstimateTokens(
			insight.AlwaysRunes(insight.RuleFor("claude-code"), "deploy", "first deploy skill", "", false) +
				insight.AlwaysRunes(insight.RuleFor("claude-code"), "deploy", "second deploy skill", "", false),
		)
		if cc.Skills != 2 || !cc.Approximate || cc.AlwaysTokens != wantCC {
			t.Errorf("claude-code = %+v, want skills=2 approx=true tokens=%d", cc, wantCC)
		}
		gc := byAgent["gemini-cli"]
		if gc.Skills != 1 || gc.Approximate {
			t.Errorf("gemini-cli = %+v, want skills=1 approx=false", gc)
		}
	})

	t.Run("ignored skills count and indeterminate-only stay apart", func(t *testing.T) {
		active := domain.Skill{ID: "lock:active", Name: "active", Description: "active description", SkillMDRunes: 100}
		ignored := domain.Skill{ID: "lock:ignored", Name: "ignored", Description: "ignored description", SkillMDRunes: 100}
		indet := domain.Skill{ID: "lock:indet", Name: "indet", Description: "maybe seen", SkillMDRunes: 100}
		mixed := domain.Skill{ID: "lock:mixed", Name: "mixed", Description: "seen directly and indet", SkillMDRunes: 100}
		unreadable := domain.Skill{ID: "lock:broken", Name: "broken", SkillMDRunes: 0}
		sightings := map[string][]app.Sighting{
			"lock:active":  {{Harness: "claude-code", Kind: app.SightingViaLink, Entry: "/h/.claude/skills/active"}},
			"lock:ignored": {{Harness: "claude-code", Kind: app.SightingViaLink, Entry: "/h/.claude/skills/ignored"}},
			"lock:indet":   {{Harness: "claude-code", Kind: app.SightingIndeterminate, Entry: "/h/.claude/skills/indet"}},
			"lock:mixed": {
				{Harness: "claude-code", Kind: app.SightingIndeterminate, Entry: "/h/.claude/skills/mixed-a"},
				{Harness: "claude-code", Kind: app.SightingDirect, Entry: "/h/.claude/skills/mixed-b"},
			},
			"lock:broken": {{Harness: "claude-code", Kind: app.SightingViaLink, Entry: "/h/.claude/skills/broken"}},
		}
		got := app.ComputeWeights(app.WeightInput{
			Skills:    []domain.Skill{active, indet, mixed, unreadable},
			Ignored:   []app.IgnoredSkill{{Skill: ignored, Entries: []string{"ignored"}}},
			Sightings: sightings,
			Agents:    []string{"claude-code"},
			Profiles:  profiles,
		})
		cc := indexAgentWeights(got.Agents)["claude-code"]
		if cc.Skills != 4 || cc.IgnoredSkills != 1 || cc.Indeterminate != 1 || cc.Unmeasured != 1 {
			t.Errorf("claude-code = %+v, want skills=4 ignored=1 indeterminate=1 unmeasured=1", cc)
		}
		rule := insight.RuleFor("claude-code")
		want := insight.EstimateTokens(
			insight.AlwaysRunes(rule, active.Name, active.Description, "", false) +
				insight.AlwaysRunes(rule, ignored.Name, ignored.Description, "", false) +
				insight.AlwaysRunes(rule, mixed.Name, mixed.Description, "", false),
		)
		if cc.AlwaysTokens != want {
			t.Errorf("claude-code AlwaysTokens = %d, want %d", cc.AlwaysTokens, want)
		}
		if _, ok := got.Skills["lock:ignored"]; !ok {
			t.Error("Weights.Skills missing ignored skill")
		}
	})

	t.Run("project skills go into their own subtotal and unmeasured counter", func(t *testing.T) {
		projSkills := []app.ProjectSkillView{
			{
				ID:         "project:.agents/skills/shared",
				Name:       "shared",
				ProjectDir: "/work/repo",
				Root:       ".agents/skills",
				Path:       "/work/repo/.agents/skills/shared",
				Links:      []string{".claude/skills/shared"},
			},
			{
				ID:         "project:.claude/skills/only-claude",
				Name:       "only-claude",
				ProjectDir: "/work/repo",
				Root:       ".claude/skills",
				Path:       "/work/repo/.claude/skills/only-claude",
			},
			{
				// Root-level unreadable marker is not a skill.
				ID:         "project:.claude/skills",
				Name:       ".claude/skills",
				ProjectDir: "/work/repo",
				Root:       ".claude/skills",
				Path:       "/work/repo/.claude/skills",
			},
		}
		got := app.ComputeWeights(app.WeightInput{
			ProjectSkills: projSkills,
			Agents:        []string{"claude-code", "codex"},
			Profiles:      profiles,
		})
		byAgent := indexAgentWeights(got.Agents)

		cc := byAgent["claude-code"]
		if cc.Skills != 0 || cc.AlwaysTokens != 0 {
			t.Errorf("project skills leaked into claude-code global totals: %+v", cc)
		}
		if cc.ProjectSkills != 2 || cc.ProjectUnmeasured != 2 || cc.ProjectTokens != 0 {
			t.Errorf("claude-code project = %+v, want skills=2 unmeasured=2 tokens=0", cc)
		}

		cx := byAgent["codex"]
		wantCXProj := insight.EstimateTokens(insight.AlwaysRunes(insight.RuleFor("codex"), "shared", "", "/work/repo/.agents/skills/shared", false))
		if cx.ProjectSkills != 1 || cx.ProjectUnmeasured != 0 || cx.ProjectTokens != wantCXProj {
			t.Errorf("codex project = %+v, want skills=1 unmeasured=0 tokens=%d", cx, wantCXProj)
		}
	})

	t.Run("runes are summed before rounding tokens to avoid drift", func(t *testing.T) {
		var skills []domain.Skill
		sightings := map[string][]app.Sighting{}
		desc := strings.Repeat("x", 404) // name(6)+desc(404)=410 -> ceil(102.5)=103 -> rounded 100 individually
		for i := range 20 {
			id := "lock:s" + string(rune('a'+i))
			name := "sk-" + string(rune('a'+i)) + "00"
			skills = append(skills, domain.Skill{ID: id, Name: name, Description: desc, SkillMDRunes: 500})
			sightings[id] = []app.Sighting{{Harness: "claude-code", Kind: app.SightingViaLink, Entry: "/h/.claude/skills/" + name}}
		}
		got := app.ComputeWeights(app.WeightInput{
			Skills:    skills,
			Sightings: sightings,
			Agents:    []string{"claude-code"},
			Profiles:  profiles,
		})
		cc := indexAgentWeights(got.Agents)["claude-code"]
		// 20 * 410 = 8200 runes -> 2050 raw -> 2100 rounded; sum of individual rounds would be 2000.
		if cc.AlwaysTokens != 2100 {
			t.Errorf("AlwaysTokens = %d, want 2100 (sum runes before rounding)", cc.AlwaysTokens)
		}
	})
}

func TestLoadDashboardWeightsAndHomeUnchanged(t *testing.T) {
	m := newMachine(t)
	_, err := m.app.SetSetting(app.KeyIgnore, "grill-with-docs", false)
	must(t, err)
	before := m.hash()

	snap, err := m.app.LoadDashboard(bg)
	must(t, err)

	// Home tree (including state and cache) must be byte-for-byte identical.
	if after := m.hash(); after != before {
		t.Fatal("LoadDashboard modified files under home/state/cache")
	}

	// Both active and ignored skills have SkillWeight entries.
	if len(snap.Weights.Skills) != len(snap.Skills)+len(snap.Ignored) {
		t.Errorf("Weights.Skills = %d, want %d (active %d + ignored %d)",
			len(snap.Weights.Skills), len(snap.Skills)+len(snap.Ignored), len(snap.Skills), len(snap.Ignored))
	}
	if _, ok := snap.Weights.Skills["lock:grill-with-docs"]; !ok {
		t.Error("Weights.Skills missing ignored skill lock:grill-with-docs")
	}

	// OFF/ skills are counted only for harnesses that still see them (codex, opencode, pi).
	byAgent := indexAgentWeights(snap.Weights.Agents)
	if !byAgent["claude-code"].ConfirmedRule || !byAgent["codex"].ConfirmedRule {
		t.Errorf("expected claude-code and codex rules confirmed: %+v, %+v", byAgent["claude-code"], byAgent["codex"])
	}
	if byAgent["opencode"].ConfirmedRule {
		t.Errorf("expected opencode rule unconfirmed: %+v", byAgent["opencode"])
	}

	// Cross-check OFF/ visibility: OFF/ skills are counted only where still visible.
	var activeWithoutOff []domain.Skill
	for _, s := range snap.Skills {
		isOff := false
		for _, id := range graphtest.OffSkills {
			if s.ID == "lock:"+id {
				isOff = true
				break
			}
		}
		if !isOff {
			activeWithoutOff = append(activeWithoutOff, s)
		}
	}
	withoutOff := indexAgentWeights(app.ComputeWeights(app.WeightInput{
		Skills:        activeWithoutOff,
		Ignored:       snap.Ignored,
		ProjectSkills: snap.ProjectSkills,
		Sightings:     snap.Sightings,
		Agents:        snap.DetectedAgents.Detected,
		Unread:        snap.Unread,
	}).Agents)
	for _, agentID := range []string{"claude-code", "codex", "opencode", "pi"} {
		seenIDs := map[string]bool{}
		for _, id := range graphtest.OffSkills {
			skillID := "lock:" + id
			for _, sg := range snap.Sightings[skillID] {
				if sg.Harness == agentID && sg.Kind != app.SightingIndeterminate {
					seenIDs[skillID] = true
				}
			}
		}
		wantDelta := len(seenIDs)
		if agentID == "claude-code" && wantDelta != 0 {
			t.Fatalf("unexpected fixture: claude-code sees %d OFF skills", wantDelta)
		}
		if agentID != "claude-code" && wantDelta == 0 {
			t.Fatalf("unexpected fixture: %s sees no OFF skills", agentID)
		}
		if gotDelta := byAgent[agentID].Skills - withoutOff[agentID].Skills; gotDelta != wantDelta {
			t.Errorf("%s OFF skill delta = %d, want %d", agentID, gotDelta, wantDelta)
		}
	}

	// Single observation: instrumented LoadDashboard still hits the store twice.
	inst := newInstrumentedMachine(t, true)
	inst.scanner.storeHits = 0
	_, err = inst.app.LoadDashboard(bg)
	must(t, err)
	if inst.scanner.storeHits != 2 {
		t.Errorf("LoadDashboard storeHits = %d, want 2 (no extra disk scans for weights/similar)", inst.scanner.storeHits)
	}
}

func TestLoadDashboardUnreadableSkillReportedUnknown(t *testing.T) {
	m := newMachine(t)
	// Add a skill folder without SKILL.md so SkillMDRunes == 0.
	m.h.WriteFile(".agents/skills/empty-meta/notes.txt", "no skill markdown here\n")
	// Add a broken symlink with no target.
	m.h.Symlink(".claude/skills/ghost-link", "../../.agents/skills/missing-target")
	before := m.hash()

	snap, err := m.app.LoadDashboard(bg)
	must(t, err)

	if m.hash() != before {
		t.Fatal("LoadDashboard wrote something")
	}
	var sawZero bool
	for _, s := range snap.Skills {
		if s.SkillMDRunes == 0 {
			sawZero = true
			sw := snap.Weights.Skills[s.ID]
			if sw.AlwaysKnown || sw.FullKnown {
				t.Errorf("skill %s with SkillMDRunes=0 reported known: %+v", s.ID, sw)
			}
		}
	}
	if !sawZero {
		t.Fatal("fixture produced no SkillMDRunes==0 skill to verify unknown weight")
	}
}

func indexAgentWeights(list []app.AgentWeight) map[string]app.AgentWeight {
	out := make(map[string]app.AgentWeight, len(list))
	for _, a := range list {
		out[a.Agent] = a
	}
	return out
}
