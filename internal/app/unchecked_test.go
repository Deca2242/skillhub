package app_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

func TestUncheckedSkills(t *testing.T) {
	t.Run("only checkable up-to-date github skills returns empty", func(t *testing.T) {
		f := newFixture(t)
		f.publish("alpha", v1)
		f.installLock(map[string]map[string]string{"alpha": v1})
		if _, err := f.app.Check(ctx, app.CheckOptions{}); err != nil {
			t.Fatal(err)
		}

		got, err := f.app.UncheckedSkills(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Errorf("UncheckedSkills() = %+v, want empty", got)
		}
	})

	t.Run("website well-known skill, manual folder, non-github clone, and check failure", func(t *testing.T) {
		f := newFixture(t)
		f.installLock(map[string]map[string]string{
			"alpha": v1,
		})
		// Add a well-known lock entry alongside alpha.
		f.home.WriteFile(".agents/skills/ui-taste/SKILL.md", "---\nname: ui-taste\ndescription: taste\n---\n")
		f.home.Symlink(".claude/skills/ui-taste", "../../.agents/skills/ui-taste")
		f.home.WriteFile(".agents/.skill-lock.json", fmt.Sprintf(`{
  "version": 3,
  "skills": {
    "alpha": {
      "source": %q,
      "sourceType": "github",
      "sourceUrl": "https://github.com/%s.git",
      "skillPath": "skills/alpha/SKILL.md",
      "skillFolderHash": "v1"
    },
    "ui-taste": {
      "source": "uizze.sh",
      "sourceType": "well-known",
      "sourceUrl": "https://uizze.sh/.well-known/agent-skills/ui-taste/SKILL.md",
      "skillPath": "SKILL.md",
      "skillFolderHash": "abc"
    }
  }
}
`, repo, repo))

		// Manual folder without origin.
		f.home.WriteFile(".claude/skills/manual-one/SKILL.md", "---\nname: manual-one\n---\n")

		// Non-GitHub git clone.
		f.home.WriteFile(".claude/skills/gitlab-skill/SKILL.md", "---\nname: gitlab-skill\n---\n")
		f.home.Mkdir(".claude/skills/gitlab-skill/.git")
		cloneRoot, err := filepath.EvalSymlinks(f.home.Path(".claude/skills/gitlab-skill"))
		if err != nil {
			t.Fatal(err)
		}
		f.git.AddClone(cloneRoot, ports.CloneStatus{
			Remote:   "https://gitlab.com/acme/gitlab-skill.git",
			Branch:   "main",
			Upstream: "origin/main",
			Head:     "1111",
			Clean:    true,
		})

		// Recent check failure for alpha.
		failedAt := t0.Add(-3 * time.Hour)
		f.saveResults(map[string]domain.TargetResult{
			"lock:alpha": {State: domain.StateCheckFailed, CheckedAt: failedAt, Detail: "gh timeout"},
		})

		got, err := f.app.UncheckedSkills(ctx)
		if err != nil {
			t.Fatal(err)
		}

		wantByID := map[string]app.UncheckedSkill{
			"lock:alpha":                    {ID: "lock:alpha", Name: "alpha", Reason: app.UncheckedCheckFailed, CheckedAt: failedAt},
			"lock:ui-taste":                 {ID: "lock:ui-taste", Name: "ui-taste", Reason: app.UncheckedWebSource},
			"dir:.claude/skills/manual-one": {ID: "dir:.claude/skills/manual-one", Name: "manual-one", Reason: app.UncheckedNoOrigin},
			"dir:.claude/skills/gitlab-skill": {
				ID:     "dir:.claude/skills/gitlab-skill",
				Name:   "gitlab-skill",
				Reason: app.UncheckedNoOrigin,
			},
		}
		if len(got) != len(wantByID) {
			t.Fatalf("len(UncheckedSkills) = %d (%+v), want %d", len(got), got, len(wantByID))
		}
		for _, item := range got {
			want, ok := wantByID[item.ID]
			if !ok {
				t.Errorf("unexpected unchecked skill: %+v", item)
				continue
			}
			if item.Name != want.Name || item.Reason != want.Reason || !item.CheckedAt.Equal(want.CheckedAt) {
				t.Errorf("for %s: got %+v, want %+v", item.ID, item, want)
			}
		}
	})

	t.Run("disabled and missing skills are excluded", func(t *testing.T) {
		f := newFixture(t)
		f.home.WriteFile(".agents/skills/OFF/parked/SKILL.md", "---\nname: parked\n---\n")
		f.home.WriteFile(".agents/.skill-lock.json", `{
  "version": 3,
  "skills": {
    "parked": {
      "source": "uizze.sh",
      "sourceType": "well-known",
      "skillPath": "SKILL.md",
      "skillFolderHash": "abc"
    },
    "ghost": {
      "source": "uizze.sh",
      "sourceType": "well-known",
      "skillPath": "SKILL.md",
      "skillFolderHash": "def"
    }
  }
}
`)

		got, err := f.app.UncheckedSkills(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Errorf("UncheckedSkills() = %+v, want empty for disabled/missing skills", got)
		}
	})
}

// With a web client, a website skill is listed only when its lock entry
// cannot be compared, and the reason says why.
func TestUncheckedSkillsOfWebsites(t *testing.T) {
	const digest = "sha256:2d434533f48272256b0cc82ef373d04fb12060ed1a004997719336d6cf1cd814"
	m := newMachine(t)
	m.withWeb(m.state, uizze())
	entry := func(name, site, digest string) domain.LockEntry {
		writeTree(t, filepath.Join(m.p.StoreDir(), name), map[string]string{"SKILL.md": "---\nname: " + name + "\n---\n"})
		return domain.LockEntry{Name: name, SourceType: "well-known", Source: "uizze.sh", SourceBaseURL: site, WellKnownDigest: digest}
	}
	entries := []domain.LockEntry{
		entry("fine", "https://uizze.sh", digest),
		entry("no-digest", "https://uizze.sh", ""),
		entry("bad-digest", "https://uizze.sh", "sha256:abc"),
		entry("no-site", "", digest),
	}
	m.writeWebLock(entries)

	got, err := m.app.UncheckedSkills(bg)
	must(t, err)
	reasons := map[string]app.UncheckedReason{}
	for _, u := range got {
		reasons[u.ID] = u.Reason
	}
	if _, ok := reasons["lock:fine"]; ok {
		t.Error("a checkable website skill is listed")
	}
	for id, want := range map[string]app.UncheckedReason{
		"lock:no-digest":  app.UncheckedNoWebDigest,
		"lock:bad-digest": app.UncheckedNoWebDigest,
		"lock:no-site":    app.UncheckedNoWebSite,
	} {
		if reasons[id] != want {
			t.Errorf("reason of %s = %q, want %q", id, reasons[id], want)
		}
	}
}

// writeWebLock writes website entries as npx skills does.
func (m *machine) writeWebLock(entries []domain.LockEntry) {
	m.t.Helper()
	var out []string
	for _, e := range entries {
		out = append(out, fmt.Sprintf(`    %q: {"source": %q, "sourceType": "well-known", "skillFolderHash": "", "sourceBaseUrl": %q, "wellKnownDigest": %q}`,
			e.Name, e.Source, e.SourceBaseURL, e.WellKnownDigest))
	}
	m.h.WriteFile(".agents/.skill-lock.json", "{\n  \"version\": 3,\n  \"skills\": {\n"+strings.Join(out, ",\n")+"\n  }\n}\n")
}
