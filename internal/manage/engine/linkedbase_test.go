package engine_test

import (
	"errors"
	iofs "io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/manage/engine"
)

// These tests cover a home whose ~/.agents is a symbolic link, as a dotfiles
// manager leaves it (S3 of odd/tasks/pre-release-fixes.md).

// linkedBaseTarget is the content of the ~/.agents link the tests create.
const linkedBaseTarget = "dotfiles/agents"

// linkBase moves ~/.agents to ~/dotfiles/agents and leaves a link to it.
func linkBase(t *testing.T, e *env) {
	t.Helper()
	must(t, os.MkdirAll(e.home.Path("dotfiles"), 0o755))
	must(t, os.Rename(e.home.Path(".agents"), e.home.Path(linkedBaseTarget)))
	e.home.Symlink(".agents", linkedBaseTarget)
}

// ownFolders are the fixed folders a user may keep behind a link: ~/.agents,
// the store and the engine's own (S3 and S18).
var ownFolders = []string{".agents", ".agents/skills", ".agents/.skillhub", ".agents/.skillhub/disabled"}

// linkFolders returns a hook that moves each folder of rels to ~/kept/<name>
// (an empty one when it is missing) and leaves a relative link to it.
func linkFolders(rels ...string) func(t *testing.T, e *env) {
	return func(t *testing.T, e *env) {
		t.Helper()
		for _, rel := range rels {
			path, kept := e.home.Path(rel), e.home.Path("kept/"+strings.ReplaceAll(rel, "/", "_"))
			must(t, os.MkdirAll(filepath.Dir(kept), 0o755))
			must(t, os.MkdirAll(path, 0o755))
			must(t, os.Rename(path, kept))
			parent, err := filepath.EvalSymlinks(filepath.Dir(path))
			must(t, err)
			real, err := filepath.EvalSymlinks(kept)
			must(t, err)
			target, err := filepath.Rel(parent, real)
			must(t, err)
			must(t, os.Symlink(target, path))
		}
	}
}

// agentsTree lists ~/.agents. For each own folder that is a link, the listing
// holds the link itself, with its content, and everything where it leads.
func agentsTree(t *testing.T, e *env) map[string]string {
	t.Helper()
	out := tree(t, e.home.Path(".agents"))
	for _, rel := range ownFolders {
		path := e.home.Path(rel)
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&iofs.ModeSymlink == 0 {
			continue
		}
		target, err := os.Readlink(path)
		must(t, err)
		out["(link) "+rel] = target
		real, err := filepath.EvalSymlinks(path)
		must(t, err)
		for sub, desc := range tree(t, real) {
			out["(target) "+rel+"/"+sub] = desc
		}
	}
	return out
}

// linkedScenarios adds every base scenario, and an enable, once per folder a
// user may link and once with all of them linked, so the failure, crash and
// recover matrices also run through the links and compare them and what they
// lead to byte for byte.
func linkedScenarios(out map[string]scenario) {
	sets := map[string]func(*testing.T, *env){"all": linkFolders(ownFolders...)}
	for _, rel := range ownFolders {
		sets[rel] = linkFolders(rel)
	}
	for set, link := range sets {
		linked := baseScenarios(link)
		linked["enable into an empty store"] = scenario{closeAction: "applied", setup: func(t *testing.T) (*env, func(*engine.Engine) error) {
			e, fp := newEnv(t)
			emptyStore(t, e, fp)
			link(t, e)
			plan := enableAlpha(t, e, fp)
			return e, func(eng *engine.Engine) error { _, err := eng.Apply(t.Context(), plan); return err }
		}}
		for name, sc := range linked {
			out["linked "+strings.ReplaceAll(set, "/", "_")+", "+name] = sc
		}
	}
}

// TestALinkedBaseTakesARoundTrip disables, enables, removes and undoes with
// ~/.agents linked: each step works and the home ends as it began, the link
// included.
func TestALinkedBaseTakesARoundTrip(t *testing.T) {
	t.Run("disable, then enable", func(t *testing.T) {
		e, fp := newEnv(t)
		noOwnLevels(t, e)
		linkBase(t, e)
		before := observeWorld(t, e)
		parkAlpha(t, e, fp)
		if absent(t, filepath.Join(fp.parked, "SKILL.md")) || !absent(t, fp.alpha) {
			t.Fatal("the disable did not park alpha")
		}
		_, err := e.clean().Apply(t.Context(), enableAlpha(t, e, fp))
		must(t, err)
		assertWorld(t, "disable then enable", observeWorld(t, e), before)
	})
	t.Run("disable, then undo", func(t *testing.T) {
		e, fp := newEnv(t)
		noOwnLevels(t, e)
		linkBase(t, e)
		plan := disableEffectPlan(t, e, e.clean(), fp)
		before := observeWorld(t, e)
		out, err := e.clean().Apply(t.Context(), plan)
		must(t, err)
		_, err = e.clean().Undo(t.Context(), out.SnapshotID)
		must(t, err)
		assertWorld(t, "disable then undo", observeWorld(t, e), before)
	})
	t.Run("remove, then restore", func(t *testing.T) {
		e, fp := newEnv(t)
		noOwnLevels(t, e)
		linkBase(t, e)
		before := observeWorld(t, e)
		out, err := e.clean().Apply(t.Context(), removeBeta(t, e, fp))
		must(t, err)
		if !absent(t, fp.beta) {
			t.Fatal("beta was not removed")
		}
		_, err = e.clean().Undo(t.Context(), out.SnapshotID)
		must(t, err)
		assertWorld(t, "remove then undo", observeWorld(t, e), before)
	})
	t.Run("project removal, then undo", func(t *testing.T) {
		e, _ := newEnv(t)
		noOwnLevels(t, e)
		linkBase(t, e)
		project := filepath.Join(filepath.Dir(e.home.Root()), "project")
		skill := filepath.Join(project, ".agents", "skills", "delta")
		must(t, os.MkdirAll(skill, 0o755))
		must(t, os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: delta\n---\nDelta.\n"), 0o644))
		before, projectBefore := observeWorld(t, e), tree(t, project)
		eng := newProjectEnabledEngine(e, &spyFiles{Files: fsadapter.NewFileOps(e.p.Guard())},
			&spyLinks{Links: fsadapter.NewLinkOps(e.p.Guard())}, &spyHash{}, project, nil)
		b := eng.NewBuilder(engine.Meta{Action: "remove",
			Project: &engine.ProjectScope{ProjectDir: project, Root: engine.ProjectRootAgents, SkillName: "delta"}})
		must(t, b.RemoveTree(skill))
		plan, err := b.Build()
		must(t, err)
		out, err := eng.Apply(t.Context(), plan)
		must(t, err)
		if !absent(t, skill) {
			t.Fatal("delta was not removed")
		}
		_, err = eng.Undo(t.Context(), out.SnapshotID)
		must(t, err)
		assertWorld(t, "project removal then undo", observeWorld(t, e), before)
		if d := diffKeys(projectBefore, tree(t, project)); len(d) != 0 {
			t.Errorf("the project differs: %q", d)
		}
	})
}

func removeBeta(t *testing.T, e *env, fp fixturePaths) engine.Plan {
	t.Helper()
	b := e.clean().NewBuilder(engine.Meta{Action: "remove"})
	must(t, b.RemoveTree(fp.beta))
	plan, err := b.Build()
	must(t, err)
	return plan
}

// badBases replace the ~/.agents link with one that leads to no folder.
func badBases() map[string]func(t *testing.T, e *env) {
	relink := func(t *testing.T, e *env, target string) {
		t.Helper()
		must(t, os.Remove(e.home.Path(".agents")))
		e.home.Symlink(".agents", target)
	}
	return map[string]func(t *testing.T, e *env){
		"broken": func(t *testing.T, e *env) { relink(t, e, "nowhere") },
		"cycle": func(t *testing.T, e *env) {
			relink(t, e, "loop")
			e.home.Symlink("loop", ".agents")
		},
		"file": func(t *testing.T, e *env) {
			e.home.WriteFile("a-file", "not a folder\n")
			relink(t, e, "a-file")
		},
	}
}

// TestALinkedBaseThatLeadsToNoFolderIsRefused breaks the ~/.agents link
// before an apply, an undo and a recover: each is refused before it writes
// anything, skillhub's own state included, and the interrupted operation
// recovers once the link is right again.
func TestALinkedBaseThatLeadsToNoFolderIsRefused(t *testing.T) {
	for name, breakBase := range badBases() {
		t.Run(name, func(t *testing.T) {
			// refused runs action over the broken base; the first operation of
			// each case already created every file of skillhub's state.
			refused := func(t *testing.T, e *env, action func() error) {
				t.Helper()
				breakBase(t, e)
				before := tree(t, e.home.Root())
				if err := action(); !errors.Is(err, engine.ErrAgentsLink) || errors.Is(err, iofs.ErrNotExist) {
					t.Errorf("error = %v, want ErrAgentsLink", err)
				}
				if after := tree(t, e.home.Root()); !reflect.DeepEqual(after, before) {
					t.Errorf("a refused operation changed %q", diffKeys(before, after))
				}
			}
			t.Run("apply", func(t *testing.T) {
				e, fp := newEnv(t)
				linkBase(t, e)
				_, err := e.clean().Apply(t.Context(), removeBeta(t, e, fp))
				must(t, err)
				// A plan that only takes a harness link away: nothing in it
				// looks at ~/.agents.
				b := e.clean().NewBuilder(engine.Meta{Action: "unlink"})
				must(t, b.Unlink(fp.link, fp.linkTarget))
				plan, err := b.Build()
				must(t, err)
				refused(t, e, func() error { _, err := e.clean().Apply(t.Context(), plan); return err })
			})
			t.Run("undo", func(t *testing.T) {
				e, fp := newEnv(t)
				linkBase(t, e)
				out, err := e.clean().Apply(t.Context(), removeBeta(t, e, fp))
				must(t, err)
				refused(t, e, func() error { _, err := e.clean().Undo(t.Context(), out.SnapshotID); return err })
			})
			for _, when := range []struct {
				name      string
				write     string // the write the crash comes after
				committed bool
			}{
				{name: "recover", write: "RemoveLink "},
				{name: "recover after the commit", write: "AppendJournal ", committed: true},
			} {
				t.Run(when.name, func(t *testing.T) {
					e, fp := newEnv(t)
					noOwnLevels(t, e)
					linkBase(t, e)
					before := observeWorld(t, e)
					// The unlink is undone first: it needs nothing of
					// ~/.agents, so only a check made up front keeps it.
					b := e.engine().NewBuilder(engine.Meta{Action: "remove"})
					must(t, b.RemoveTree(fp.beta))
					must(t, b.Unlink(fp.link, fp.linkTarget))
					plan, err := b.Build()
					must(t, err)
					e.files.afterWrite = func(_ int, line string) {
						if strings.HasPrefix(line, when.write) {
							e.files.afterWrite = nil
							e.files.arm(0, crashBefore) // arm restarts the count
						}
					}
					if _, err := e.engine().Apply(t.Context(), plan); !errors.Is(err, errInjected) {
						t.Fatalf("Apply() = %v, want the injected crash", err)
					}
					if !recordExists(t, e.p) {
						t.Fatal("the crash left no record")
					}
					refused(t, e, func() error { _, err := e.clean().Recover(t.Context()); return err })

					must(t, os.Remove(e.home.Path(".agents")))
					e.home.Symlink(".agents", linkedBaseTarget)
					res, err := e.clean().Recover(t.Context())
					must(t, err)
					if res.Committed != when.committed || res.RolledBack == when.committed || recordExists(t, e.p) {
						t.Errorf("Recover() = %+v, record %t", res, recordExists(t, e.p))
					}
					if !when.committed {
						assertWorld(t, "recover with the link back", observeWorld(t, e), before)
					}
				})
			}
		})
	}
}
