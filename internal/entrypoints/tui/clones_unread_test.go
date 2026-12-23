package tui_test

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/charmbracelet/x/ansi"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/settings"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

func addReadableCloneTUI(t *testing.T, f *fixture) {
	t.Helper()
	const cloneRepo = "acme/clone"
	v1 := map[string]string{"skills/alpha/SKILL.md": "---\nname: alpha-clone\ndescription: v1\n---\none\n"}
	v2 := map[string]string{"skills/alpha/SKILL.md": "---\nname: alpha-clone\ndescription: v2\n---\ntwo\n"}
	f.gh.AddRepo(cloneRepo, "main")
	up := filepath.Join(t.TempDir(), "clone-upstream")
	writeTree(t, up, v1)
	c1 := f.gh.Commit(t, cloneRepo, "main", up)
	t1 := hashOf(t, up)
	if err := os.RemoveAll(up); err != nil {
		t.Fatal(err)
	}
	writeTree(t, up, v2)
	c2 := f.gh.Commit(t, cloneRepo, "main", up)
	t2 := hashOf(t, up)

	root := f.home.Path(".claude/skills/clone")
	writeTree(t, root, v1)
	f.home.WriteFile(".claude/skills/clone/.git/HEAD", "ref: refs/heads/main\n")
	c := f.git.AddClone(root, ports.CloneStatus{
		Remote: "git@github.com:acme/clone.git", Branch: "main", Upstream: "origin/main", Head: c1, Clean: true,
	})
	c.AddCommit(c1, "", t1)
	c.AddCommit("origin/main", c1, t1)
	c.AddRemoteCommit(c2, c1, t2)
}

func makeUnreadableCloneTUI(t *testing.T, f *fixture, rel string) string {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	dir := f.home.Path(rel)
	writeTree(t, dir, map[string]string{
		"SKILL.md": "---\nname: hidden-clone\ndescription: hidden\n---\n",
	})
	f.home.WriteFile(filepath.Join(rel, ".git/HEAD"), "ref: refs/heads/main\n")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	return dir
}

func TestUpdatesTabReportsUnreadableClone(t *testing.T) {
	langs := []struct {
		lang       string
		wantWarn   string
		wantNote   string
		wantStatus string
		plainDone  string
	}{
		{"es", "No se pudo leer ", "Se muestra lo que sí se leyó.", "no se pudieron leer", "Revisión completada."},
		{"en", "Could not read ", "What could be read is shown.", "could not be read", "Review finished."},
	}
	cases := []struct {
		name     string
		readable bool
	}{
		{"only unreadable clone", false},
		{"with a readable clone", true},
	}

	for _, l := range langs {
		for _, tc := range cases {
			t.Run(l.lang+"/"+tc.name, func(t *testing.T) {
				if l.lang == "en" {
					text.UseLanguage("en")
					t.Cleanup(func() { text.UseLanguage("es") })
				}
				f := newFixture(t)
				if tc.readable {
					addReadableCloneTUI(t, f)
				}
				badDir := makeUnreadableCloneTUI(t, f, ".claude/skills/bad-clone")

				m := openSized(t, f.newApp(), 160, 40)
				pressRun(m, "2")
				pressRun(m, "r")

				got := squash(ansi.Strip(m.View().Content))
				if !strings.Contains(got, squash(l.wantWarn+badDir)) {
					t.Errorf("Updates view does not name unreadable clone %s:\n%s", badDir, m.View().Content)
				}
				if !strings.Contains(got, squash(l.wantNote)) {
					t.Errorf("Updates view lacks unread note:\n%s", m.View().Content)
				}
				if !strings.Contains(got, squash(l.wantStatus)) {
					t.Errorf("Updates status does not warn about unreadable places:\n%s", m.View().Content)
				}
				if strings.Contains(got, squash(l.plainDone)) {
					t.Errorf("Updates status claimed plain completion despite unread clone:\n%s", m.View().Content)
				}
				if tc.readable && !strings.Contains(got, "clone") {
					t.Errorf("Updates view lost the readable clone update:\n%s", m.View().Content)
				}
			})
		}
	}
	_ = app.ReadWarning{}
}

type oneShotUnreadScanner struct {
	inner ports.SkillDirScanner
	dir   string
	path  string
	fire  atomic.Bool
}

func (s *oneShotUnreadScanner) Scan(dir string) ([]ports.DirEntry, error) {
	entries, err := s.inner.Scan(dir)
	if err != nil || filepath.Clean(dir) != s.dir || !s.fire.CompareAndSwap(true, false) {
		return entries, err
	}
	return entries, &ports.IncompleteScanError{
		Dir:        dir,
		Unreadable: []ports.Unreadable{{Path: s.path, Vanished: true}},
	}
}

func TestUpdatesTabShowsUnreadOnlyFromCheckWithoutDuplicating(t *testing.T) {
	f := newFixture(t)
	addReadableCloneTUI(t, f)
	p := f.home.Paths()
	files := fsadapter.NewFileOps(p.Guard())
	claude := f.home.Path(".claude/skills")
	vanished := filepath.Join(claude, "transient-clone")
	scanner := &oneShotUnreadScanner{
		inner: fsadapter.NewScanner(p.Guard()),
		dir:   claude,
		path:  vanished,
	}
	a, err := app.New(app.Deps{
		Paths: p, Agents: []domain.AgentProfile{{ID: "claude-code", GlobalDir: ".claude/skills"}},
		Files: files, Dirs: scanner, Lock: skillslock.New(p, files),
		State: statefile.New(p), Settings: settings.New(p),
		GitHub: f.gh, Git: f.git, Notifier: f.notifier, Background: f.bg, Clock: f.clock,
	})
	if err != nil {
		t.Fatal(err)
	}

	m := openSized(t, a, 160, 40)
	pressRun(m, "2")
	scanner.fire.Store(true)
	pressRun(m, "r")

	got := squash(ansi.Strip(m.View().Content))
	if count := strings.Count(got, squash("No se pudo leer "+vanished)); count != 1 {
		t.Errorf("expected transient check warning exactly once, got %d:\n%s", count, m.View().Content)
	}
	if !strings.Contains(got, squash("desapareció mientras se leía")) {
		t.Errorf("expected vanished cause in Updates tab:\n%s", m.View().Content)
	}
	if !strings.Contains(got, squash("no se pudieron leer algunos lugares")) {
		t.Errorf("expected unread warning status:\n%s", m.View().Content)
	}
}
