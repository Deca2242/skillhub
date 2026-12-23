package install_test

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/Deca2242/skillhub/internal/graph"
	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/manage/install"
	"github.com/Deca2242/skillhub/internal/manage/toggle"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// TestResolveRefusesExactlyTheKeysTheGraphSetsAside builds the real graph
// over a store folder of each key: a key it does not list as a skill could
// never be removed, disabled or updated, so it is refused before anything is
// staged; every other key still resolves.
func TestResolveRefusesExactlyTheKeysTheGraphSetsAside(t *testing.T) {
	refused := 0
	for _, tt := range []struct{ name, key string }{
		{"_shared", "_shared"},
		{"_Shared", "_shared"},
		{"_other", "_other"},
		{"shared", "shared"},
		{"shared_", "shared_"},
		{"OFF", "off"},
		{".git", "git"},
		{".hidden", "hidden"},
		{"synced", "synced"},
		{"tool", "tool"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSite(t, false)
			s.publish("acme/tool", "main", map[string]string{"skills/x/SKILL.md": skillMD(tt.name, "One.")})
			before := s.everything()

			res, err := s.resolve("acme/tool")

			sameHome(t, "resolve", before, s.everything())
			s.home.WriteFile(".agents/skills/"+tt.key+"/SKILL.md", skillMD(tt.name, "One."))
			entry := s.home.Path(".agents/skills/" + tt.key)
			listed := slices.ContainsFunc(s.graph().Folders, func(f graph.Folder) bool { return f.Entry == entry })
			if listed {
				if err != nil || res.Key != tt.key {
					t.Errorf("Resolve = key %q, %v; the graph lists the folder, want %q", res.Key, err, tt.key)
				}
				return
			}
			refused++
			if !errors.Is(err, toggle.ErrForeignZone) {
				t.Errorf("Resolve = key %q, %v; the graph sets the folder aside, want ErrForeignZone", res.Key, err)
			}
		})
	}
	if refused != 2 {
		t.Errorf("the graph set aside %d of the names, want the 2 spellings of _shared", refused)
	}
}

// TestPlanRefusesAReservedKey: the plan refuses on its own a review of a
// reserved key, from GitHub or from a website, for an install and for a
// reinstall, and writes nothing.
func TestPlanRefusesAReservedKey(t *testing.T) {
	sources := map[string]func(s *site) install.Resolved{
		"github": func(s *site) install.Resolved {
			s.publish("acme/tool", "main", tool)
			res, err := s.resolve("acme/tool")
			must(s.t, err)
			return res
		},
		"website": func(s *site) install.Resolved {
			res, err := webResolve(s.t, uizzeWeb(), "https://uizze.sh@ui-taste")
			must(s.t, err)
			return res
		},
	}
	for name, resolved := range sources {
		for _, reinstall := range []bool{false, true} {
			t.Run(name+map[bool]string{false: " install", true: " reinstall"}[reinstall], func(t *testing.T) {
				s := newSite(t, false)
				res := resolved(s)
				res.Name, res.Key = "_shared", "_shared"
				rev, err := s.preparer().Prepare(context.Background(), res)
				must(t, err)
				plan := s.planner().Install
				if reinstall {
					plan = s.planner().Reinstall
				}
				refusesPlan(t, s, func() (install.Proposal, error) { return plan(rev, targets) })
			})
		}
	}
}

// TestInstallRefusesALinkInAProviderZone: ~/.claude/skills/synced belongs to
// a provider, so a skill of that key cannot be linked there: neither the
// graph nor a later removal would see the link. The store folder itself is a
// skill like any other, and installs without that target.
func TestInstallRefusesALinkInAProviderZone(t *testing.T) {
	s := newSite(t, false)
	w := fakes.NewWeb()
	const base = "https://ex.com/.well-known/agent-skills/"
	w.Serve(base+"index.json", []byte(`{"skills":[{"name":"synced","description":"S.","files":["SKILL.md"]}]}`))
	w.Serve(base+"synced/SKILL.md", []byte(skillMD("synced", "S.")))
	rev := s.webReview(w, "https://ex.com")

	refusesPlan(t, s, func() (install.Proposal, error) { return s.planner().Install(rev, []string{"claude-code"}) })

	pr, err := s.planner().Install(rev, nil)
	if err != nil {
		t.Fatalf("Install without targets = %v", err)
	}
	if _, err := s.engine().Apply(t.Context(), pr.Plan); err != nil {
		t.Fatalf("Apply = %v", err)
	}
	if !slices.ContainsFunc(s.graph().Skills, func(k graph.Skill) bool { return k.LockKey == "synced" && k.Canonical != "" }) {
		t.Errorf("the installed skill is not in the graph: %+v", s.graph().Skills)
	}
}

// TestResolveLockedKeepsAProjectSkillOfAReservedName: the keys are reserved
// in the global store only; a project lock may record any name.
func TestResolveLockedKeepsAProjectSkillOfAReservedName(t *testing.T) {
	w := newWorld(t)
	commit, _ := w.publish("acme/tools", "main", map[string]string{"skills/_shared/SKILL.md": skillMD("_shared", "Notes.")})
	res, err := w.resolver().ResolveLocked(context.Background(), install.Locked{
		Key: "_shared", Source: "acme/tools", SourceType: "github", SkillPath: "skills/_shared/SKILL.md", Commit: commit,
	})
	if err != nil || res.Key != "_shared" {
		t.Fatalf("ResolveLocked = key %q, %v", res.Key, err)
	}
	if _, err := w.preparer().Prepare(context.Background(), res); err != nil {
		t.Errorf("Prepare = %v", err)
	}
}

// refusesPlan checks that plan is refused as a foreign zone with nothing
// written.
func refusesPlan(t *testing.T, s *site, plan func() (install.Proposal, error)) {
	t.Helper()
	home0, lock0, state0 := s.everything(), s.lockBytes(), s.state()
	pr, err := plan()
	if !errors.Is(err, toggle.ErrForeignZone) || len(pr.Plan.Steps) != 0 {
		t.Errorf("plan = %d steps, %v; want none and ErrForeignZone", len(pr.Plan.Steps), err)
	}
	sameHome(t, "refused plan", home0, s.everything())
	if !bytes.Equal(s.lockBytes(), lock0) || !reflect.DeepEqual(s.state(), state0) {
		t.Error("a refused plan changed the lock or the state")
	}
	if exists(t, engine.RecordFile(s.p)) {
		t.Error("a refused plan left a record")
	}
}
