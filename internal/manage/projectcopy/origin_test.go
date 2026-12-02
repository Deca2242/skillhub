package projectcopy_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/projectlock"
	"github.com/Deca2242/skillhub/internal/manage/projectcopy"
)

func rawEntry(fields string) []byte { return []byte("{" + fields + "}") }

func TestSpecFromEntryDecidesWhatIsCopiedWithItsLockEntry(t *testing.T) {
	const h = alphaHash
	cases := []struct {
		name     string
		raw      string
		wantNil  bool
		wantCode string
		extra    []string
		check    func(t *testing.T, s *projectcopy.LockSpec)
	}{
		{name: "github keeps source commit and path", raw: `"source":"example/demo-skills","commit":"` + commitDemo + `","sourceType":"github","skillPath":"skills/alpha/SKILL.md","computedHash":"` + h + `"`,
			check: func(t *testing.T, s *projectcopy.LockSpec) {
				if s.Source != "example/demo-skills" || s.Commit != commitDemo || s.SkillPath != "skills/alpha/SKILL.md" || s.OriginHash != h {
					t.Fatalf("%+v", s)
				}
			}},
		{name: "github drops the ref and says so", raw: `"source":"a/b","ref":"v1","commit":"` + commitDemo + `","sourceType":"github","skillPath":"x/SKILL.md","computedHash":"` + h + `"`,
			extra: []string{projectcopy.WarnRefDropped}},
		{name: "github keeps skillName", raw: `"source":"a/b","sourceType":"github","skillPath":"x/SKILL.md","skillName":"zeta","computedHash":"` + h + `"`,
			check: func(t *testing.T, s *projectcopy.LockSpec) {
				if s.SkillName != "zeta" {
					t.Fatalf("%+v", s)
				}
			}},
		{name: "git keeps its url", raw: `"source":"https://g.example.com/t.git","sourceUrl":"https://g.example.com/t.git","sourceType":"git","skillPath":"t/SKILL.md","computedHash":"` + h + `"`,
			check: func(t *testing.T, s *projectcopy.LockSpec) {
				if s.SourceURL != "https://g.example.com/t.git" {
					t.Fatalf("%+v", s)
				}
			}},
		{name: "local is files only", raw: `"source":"../x","sourceType":"local","computedHash":"` + h + `"`, wantNil: true, wantCode: projectcopy.WarnOriginLocal},
		{name: "node_modules is files only", raw: `"source":"pkg","sourceType":"node_modules","skillPath":"x/SKILL.md","computedHash":"` + h + `"`, wantNil: true, wantCode: projectcopy.WarnOriginLocal},
		{name: "via is files only", raw: `"source":"a/b","sourceType":"github","skillPath":"x/SKILL.md","computedHash":"` + h + `","via":"sync"`, wantNil: true, wantCode: projectcopy.WarnOriginLocal},
		{name: "gitlab is not written", raw: `"source":"a/b","sourceType":"gitlab","skillPath":"x/SKILL.md","computedHash":"` + h + `"`, wantNil: true, wantCode: projectcopy.WarnOriginUnsupported},
		{name: "complete well-known is copied", raw: `"source":"example.com","sourceUrl":"https://example.com","sourceType":"well-known","computedHash":"` + h + `","wellKnownDigest":"abc"`,
			check: func(t *testing.T, s *projectcopy.LockSpec) {
				if s.SourceType != "well-known" || s.WellKnownDigest != "abc" || s.SourceURL != "https://example.com" {
					t.Fatalf("%+v", s)
				}
			}},
		{name: "well-known with a ref is files only", raw: `"source":"example.com","sourceUrl":"https://example.com","ref":"v1","sourceType":"well-known","computedHash":"` + h + `","wellKnownDigest":"abc"`, wantNil: true, wantCode: projectcopy.WarnOriginIncomplete},
		{name: "well-known without its digest is files only", raw: `"source":"example.com","sourceUrl":"https://example.com","sourceType":"well-known","computedHash":"` + h + `"`, wantNil: true, wantCode: projectcopy.WarnOriginIncomplete},
		{name: "complete download is copied", raw: `"source":"https://x.example/s.zip","sourceUrl":"https://x.example/s.zip","sourceType":"download","skillPath":"s/SKILL.md","computedHash":"` + h + `"`,
			check: func(t *testing.T, s *projectcopy.LockSpec) {
				if s.SourceType != "download" || s.SkillPath != "s/SKILL.md" {
					t.Fatalf("%+v", s)
				}
			}},
		{name: "download with an unknown field is files only", raw: `"source":"https://x.example/s.zip","sourceUrl":"https://x.example/s.zip","sourceType":"download","skillPath":"s/SKILL.md","computedHash":"` + h + `","version":"2"`, wantNil: true, wantCode: projectcopy.WarnOriginIncomplete},
		{name: "an entry without a hash cannot be checked", raw: `"source":"a/b","sourceType":"github","skillPath":"x/SKILL.md"`, wantNil: true, wantCode: projectcopy.WarnOriginModified},
		{name: "global entry is checked by its tree hash", raw: `"source":"a/b","sourceType":"github","skillPath":"x/SKILL.md","skillFolderHash":"abc123","installedAt":"2026-01-01T00:00:00.000Z"`,
			check: func(t *testing.T, s *projectcopy.LockSpec) {
				if s.OriginTree != "abc123" || s.OriginHash != "" {
					t.Fatalf("%+v", s)
				}
			}},
		{name: "not json", raw: `not json`, wantNil: true, wantCode: projectcopy.WarnOriginUnsupported},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			raw := rawEntry(c.raw)
			if c.name == "not json" {
				raw = []byte(c.raw)
			}
			spec, code, extra := projectcopy.SpecFromEntry(raw)
			if (spec == nil) != c.wantNil || code != c.wantCode || !slices.Equal(extra, c.extra) {
				t.Fatalf("spec %+v, code %q, extra %v", spec, code, extra)
			}
			if c.check != nil {
				c.check(t, spec)
			}
		})
	}
}

func TestACopyChangedAfterItWasRecordedGetsNoEntryAndAWarning(t *testing.T) {
	w := newWorld(t)
	src := w.alpha()
	src.Lock.OriginHash = "0000000000000000000000000000000000000000000000000000000000000000"
	p, err := w.planner.Plan([]projectcopy.Source{src, w.beta()})
	must(t, err)
	w.apply(p)
	l := w.lock()
	if strings.Contains(l, "\"alpha\"") || !strings.Contains(l, "\"beta\"") {
		t.Fatalf("lock:\n%s", l)
	}
	if b, _ := os.ReadFile(w.path(".agents/skills/alpha/SKILL.md")); string(b) != alphaSkillMD {
		t.Fatalf("alpha was not copied: %q", b)
	}
	if !slices.Equal(p.Preview.Warnings, []projectcopy.Warning{{Skill: "alpha", Code: projectcopy.WarnOriginModified}}) {
		t.Fatalf("warnings %+v", p.Preview.Warnings)
	}
	if p.Preview.Skills[0].LockEntry || !p.Preview.Skills[1].LockEntry {
		t.Fatalf("preview %+v", p.Preview.Skills)
	}
}

func TestAnUnchangedCopyKeepsItsEntryWhenTheOriginHashMatches(t *testing.T) {
	w := newWorld(t)
	src := w.alpha()
	src.Lock.OriginHash = alphaHash
	p, err := w.planner.Plan([]projectcopy.Source{src})
	must(t, err)
	w.apply(p)
	want := "{\n  \"version\": 2,\n  \"skills\": {\n    \"alpha\": " + entry("example/demo-skills", commitDemo, "skills/alpha/SKILL.md", alphaHash) + "\n  }\n}\n"
	if w.lock() != want {
		t.Fatalf("lock:\n%s", w.lock())
	}
	if len(p.Preview.Warnings) != 0 || !p.Preview.OtherAgentsNotLinked {
		t.Fatalf("preview %+v", p.Preview)
	}
}

func TestAWellKnownEntryIsWrittenInTheOrderOfNpx(t *testing.T) {
	w := newWorld(t)
	src := w.source("iota", map[string]string{"SKILL.md": gammaSkillMD},
		&projectcopy.LockSpec{Source: "example.com", SourceType: "well-known", SourceURL: "https://example.com", WellKnownDigest: "dg", OriginHash: gammaHash})
	p, err := w.planner.Plan([]projectcopy.Source{src})
	must(t, err)
	w.apply(p)
	want := "{\n  \"version\": 2,\n  \"skills\": {\n    \"iota\": {\n      \"source\": \"example.com\",\n      \"sourceUrl\": \"https://example.com\",\n      \"sourceType\": \"well-known\",\n      \"computedHash\": \"" + gammaHash + "\",\n      \"wellKnownDigest\": \"dg\"\n    }\n  }\n}\n"
	if w.lock() != want {
		t.Fatalf("lock:\n%s\nwant:\n%s", w.lock(), want)
	}
}

func TestPlanKeyedGivesTheSameIdentifierAndDiscardRemovesTheStaging(t *testing.T) {
	w := newWorld(t)
	a, err := w.planner.PlanKeyed("0123456789ab", []projectcopy.Source{w.alpha()})
	must(t, err)
	b, err := w.planner.PlanKeyed("0123456789ab", []projectcopy.Source{w.alpha()})
	must(t, err)
	if a.ID == "" || a.ID != b.ID {
		t.Fatalf("ids %q and %q", a.ID, b.ID)
	}
	c, err := w.planner.Plan([]projectcopy.Source{w.alpha()})
	must(t, err)
	if c.ID == a.ID {
		t.Fatal("an unkeyed plan has the identifier of a keyed one")
	}
	must(t, c.Discard())
	must(t, b.Discard())
	must(t, b.Discard())
	if !w.stagingEmpty() {
		t.Fatal("Discard left the staging")
	}
	for _, k := range []string{"", "xyz", "../../etc"} {
		if _, err := w.planner.PlanKeyed(k, []projectcopy.Source{w.alpha()}); err == nil {
			t.Fatalf("key %q was accepted", k)
		}
	}
}

func TestPresentSeesFoldersLinksAndLockEntries(t *testing.T) {
	w := newWorld(t)
	write(t, w.dir, ".claude/skills/here/SKILL.md", "---\nname: here\n---\n")
	write(t, w.dir, "skills-lock.json", "{\n  \"version\": 2,\n  \"skills\": {\n    \"entryonly\": "+entry("a/b", commitDemo, "x/SKILL.md", alphaHash)+"\n  }\n}\n")
	for name, want := range map[string]bool{"here": true, "entryonly": true, "Entryonly": true, "absent": false} {
		got, err := w.planner.Present(name)
		must(t, err)
		if got != want {
			t.Errorf("Present(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestPresentSeesAFolderUnderTheNameTheOriginHasNotOnlyTheSanitizedOne(t *testing.T) {
	w := newWorld(t)
	write(t, w.dir, ".claude/skills/MySkill/SKILL.md", "---\nname: MySkill\n---\n")
	write(t, w.dir, ".agents/skills/My Tool/SKILL.md", "---\nname: My Tool\n---\n")
	for name, want := range map[string]bool{"MySkill": true, "My Tool": true, "Other Thing": false} {
		got, err := w.planner.Present(name)
		must(t, err)
		if got != want {
			t.Errorf("Present(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestPresentDoesNotTakeAnUnreadablePlaceForAbsent(t *testing.T) {
	w := newWorld(t)
	write(t, w.dir, "skills-lock.json", "{not json")
	if _, err := w.planner.Present("x"); err == nil {
		t.Fatal("an unreadable lock counted as absent")
	}
}

func originProject(t *testing.T, w *world) (dir string, proj projectcopy.Project, lock projectcopy.Lock) {
	t.Helper()
	dir = filepath.Join(filepath.Dir(w.h.Root()), "origin-project")
	must(t, os.MkdirAll(dir, 0o755))
	files := fsadapter.NewFileOps(w.h.Paths().Guard())
	return dir, fsadapter.NewProjectOps(w.h.Paths().Guard()), projectlock.New(w.h.Paths(), dir, files, files)
}

func TestReadProjectOriginFollowsTheLayoutAndTheLock(t *testing.T) {
	w := newWorld(t)
	dir, proj, lock := originProject(t, w)
	// npx layout: real folder in .agents/skills, link in .claude/skills.
	write(t, dir, ".agents/skills/alpha/SKILL.md", alphaSkillMD)
	write(t, dir, ".agents/skills/alpha/references/guide.md", alphaGuide)
	must(t, os.MkdirAll(filepath.Join(dir, ".claude/skills"), 0o755))
	must(t, os.Symlink("../../.agents/skills/alpha", filepath.Join(dir, ".claude/skills/alpha")))
	// A manual skill and one only linked from outside.
	write(t, dir, ".claude/skills/manual/SKILL.md", "---\nname: manual\n---\n")
	outside := filepath.Join(filepath.Dir(w.h.Root()), "store", "outer")
	write(t, outside, "SKILL.md", "---\nname: outer\n---\n")
	must(t, os.Symlink(outside, filepath.Join(dir, ".claude/skills/outer")))
	write(t, dir, "skills-lock.json", "{\n  \"version\": 2,\n  \"skills\": {\n    \"alpha\": "+entry("example/demo-skills", commitDemo, "skills/alpha/SKILL.md", alphaHash)+"\n  }\n}\n")

	got, err := projectcopy.ReadProjectOrigin(proj, lock, dir)
	must(t, err)
	if len(got.Unread) != 0 {
		t.Fatalf("unread %v", got.Unread)
	}
	var names []string
	by := map[string]projectcopy.Candidate{}
	for _, c := range got.Candidates {
		names = append(names, c.Name)
		by[c.Name] = c
	}
	if !slices.Equal(names, []string{"alpha", "manual", "outer"}) {
		t.Fatalf("names %v", names)
	}
	if a := by["alpha"]; a.Linked || a.Lock == nil || a.Lock.Commit != commitDemo || a.Lock.OriginHash != alphaHash || !strings.HasSuffix(a.Dir, ".agents/skills/alpha") {
		t.Fatalf("alpha %+v", a)
	}
	if m := by["manual"]; m.Lock != nil || len(m.Warnings) != 0 {
		t.Fatalf("manual %+v", m)
	}
	if o := by["outer"]; !o.Linked || o.Lock != nil {
		t.Fatalf("outer %+v", o)
	}
}

func TestReadProjectOriginWithAnUnreadableLockOffersFilesOnly(t *testing.T) {
	w := newWorld(t)
	dir, proj, lock := originProject(t, w)
	write(t, dir, ".agents/skills/alpha/SKILL.md", alphaSkillMD)
	write(t, dir, "skills-lock.json", "{\n  \"version\": 3,\n  \"skills\": {}\n}\n")
	got, err := projectcopy.ReadProjectOrigin(proj, lock, dir)
	must(t, err)
	if len(got.Candidates) != 1 || got.Candidates[0].Lock != nil || !slices.Equal(got.Candidates[0].Warnings, []string{projectcopy.WarnLockUnread}) {
		t.Fatalf("%+v", got)
	}
}
