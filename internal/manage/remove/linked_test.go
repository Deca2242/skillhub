package remove_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/manage/remove"
	"github.com/Deca2242/skillhub/internal/shared/domain"
)

// linkLock moves the lock to a dotfiles folder, with a mode of its own, and
// leaves a link to it.
func (e *env) linkLock() {
	e.t.Helper()
	lock := e.h.Paths().SkillsLockFile()
	target := filepath.Join(e.h.Mkdir("dotfiles/agents"), "lock.json")
	must(e.t, os.Rename(lock, target))
	must(e.t, os.Chmod(target, 0o600))
	must(e.t, os.Symlink("../dotfiles/agents/lock.json", lock))
}

// TestRemovingTheLastEntryOfALinkedLock: a lock that is a symlink is never
// deleted. Every way of removing its last skill leaves the link and an empty
// lock behind it, and undo gives back the same bytes; a regular lock is still
// deleted.
func TestRemovingTheLastEntryOfALinkedLock(t *testing.T) {
	const key = "solo"
	ways := []struct {
		name   string
		folder string
		setup  func(e *env)
		plan   func(e *env) (remove.Plan, error)
	}{
		{"in the store", ".agents/skills/solo", func(*env) {},
			func(e *env) (remove.Plan, error) { return e.remover().Remove(key) }},
		{"in OFF", ".agents/skills/OFF/solo", func(*env) {},
			func(e *env) (remove.Plan, error) { return e.remover().Remove("lock:solo") }},
		{"as a group", ".agents/skills/solo",
			func(e *env) {
				e.h.WriteFile(".codex/skills/solo/SKILL.md", graphtest.SkillMD(key, key))
			},
			func(e *env) (remove.Plan, error) { return e.remover().RemoveGroup("lock:solo") }},
	}
	for _, way := range ways {
		for _, linked := range []bool{false, true} {
			name := way.name + " with a regular lock"
			if linked {
				name = way.name + " with a linked lock"
			}
			t.Run(name, func(t *testing.T) {
				e := newEnv(t)
				lock := e.h.Paths().SkillsLockFile()
				e.h.WriteFile(way.folder+"/SKILL.md", graphtest.SkillMD(key, key))
				e.addEntry(key, "owner/solo", "skills/solo/SKILL.md", e.treeSHA(way.folder))
				way.setup(e)
				if linked {
					e.linkLock()
				}
				data, err := os.ReadFile(lock)
				must(t, err)
				before := e.everything()

				plan, err := way.plan(e)
				must(t, err)
				e.sameAs(before, "planning")

				if pv := plan.Preview; pv.LockEntry == nil || pv.LockEntry.Name != key || pv.LockEntry.DeletesLock == linked {
					t.Errorf("LockEntry = %+v, want solo with DeletesLock = %v", pv.LockEntry, !linked)
				}

				out := e.apply(plan)

				if exists(t, e.h.Path(way.folder)) {
					t.Error("the folder is still there")
				}
				if !linked {
					if exists(t, lock) {
						t.Error("the lock is still there after removing its last entry")
					}
				} else {
					if target, err := os.Readlink(lock); err != nil || target != "../dotfiles/agents/lock.json" {
						t.Errorf("the lock is no longer the user's link: %q, %v", target, err)
					}
					if got, want := fileOrAbsent(t, lock), withoutEntry(t, data, key); got != want {
						t.Errorf("lock after =\n%s\nwant\n%s", got, want)
					}
				}

				e.undo(out)
				e.sameAs(before, "remove and undo")
			})
		}
	}
}

// TestAnOffCopyOfASkillLinkedOutsideIsNotRemoved: the store entry of the key
// is a link that leaves the known roots, so the lock entry is that skill's,
// and the folder in OFF/ is another copy. Removing it with the entry would
// leave the active skill without its origin: every selector that reaches the
// pair is refused as naming two skills.
func TestAnOffCopyOfASkillLinkedOutsideIsNotRemoved(t *testing.T) {
	const key = "linked"
	setup := func(t *testing.T) *env {
		e := newEnv(t)
		e.skill("other")
		e.addEntry("other", "owner/other", "skills/other/SKILL.md", e.treeSHA(".agents/skills/other"))
		e.h.WriteFile(".agents/skills/OFF/linked/SKILL.md", graphtest.SkillMD(key, "the old copy"))
		e.h.WriteFile(".codex/skills/linked/SKILL.md", graphtest.SkillMD(key, "the old copy"))
		e.addEntry(key, "owner/linked", "skills/linked/SKILL.md", e.treeSHA(".agents/skills/OFF/linked"))
		return e
	}
	single := func(target string) func(e *env) (remove.Plan, error) {
		return func(e *env) (remove.Plan, error) {
			return e.remover().RemoveWithOptions(target, remove.Options{AllowProvider: true})
		}
	}
	ways := []struct {
		name string
		plan func(e *env) (remove.Plan, error)
		// alone is what the selector answers when the store has no such link.
		alone error
	}{
		{"by key", single(key), remove.ErrNotFound},
		{"by lock entry", single("lock:linked"), nil},
		{"by folder", single("dir:.agents/skills/OFF/linked"), nil},
		{"as a group", func(e *env) (remove.Plan, error) { return e.remover().RemoveGroup("lock:linked") }, nil},
	}
	for _, way := range ways {
		t.Run(way.name, func(t *testing.T) {
			for name, link := range map[string]func(e *env){
				"a working skill": func(e *env) {
					e.h.WriteFile("dotfiles/linked/SKILL.md", graphtest.SkillMD(key, "the active one"))
					e.h.Symlink(".agents/skills/linked", "../../dotfiles/linked")
				},
				"a target that is not there": func(e *env) {
					e.h.Symlink(".agents/skills/linked", "../../dotfiles/not-mounted")
				},
			} {
				e := setup(t)
				link(e)
				before := e.everything()
				plan, err := way.plan(e)
				if !errors.Is(err, remove.ErrAmbiguous) || len(plan.Plan.Steps) != 0 {
					t.Errorf("linked to %s: %v, %v, want ErrAmbiguous and no plan", name, stepKinds(plan.Plan), err)
				}
				e.sameAs(before, "a refused removal")
			}

			e := setup(t)
			before := e.everything()
			plan, err := way.plan(e)
			if !errors.Is(err, way.alone) {
				t.Fatalf("without the link: error = %v, want %v", err, way.alone)
			}
			if way.alone != nil {
				return
			}
			if plan.Preview.LockEntry == nil || plan.Preview.LockEntry.Name != key {
				t.Errorf("without the link: LockEntry = %+v, want linked", plan.Preview.LockEntry)
			}
			e.undo(e.apply(plan))
			e.sameAs(before, "remove and undo")
		})
	}
}

// Without a lock entry there is nothing to confuse: the folder in OFF/ is a
// skill of its own, and removing it leaves the link alone.
func TestAnOffFolderWithoutALockEntryIsStillRemoved(t *testing.T) {
	e := newEnv(t)
	e.h.WriteFile(".agents/skills/OFF/linked/SKILL.md", graphtest.SkillMD("linked", "the old copy"))
	e.h.WriteFile("dotfiles/linked/SKILL.md", graphtest.SkillMD("linked", "the active one"))
	link := e.h.Symlink(".agents/skills/linked", "../../dotfiles/linked")
	before := e.everything()

	out := e.apply(e.plan("dir:.agents/skills/OFF/linked"))

	if exists(t, e.h.Path(".agents/skills/OFF/linked")) || !exists(t, link) {
		t.Error("want the folder in OFF/ gone and the link kept")
	}
	e.undo(out)
	e.sameAs(before, "remove and undo")
}

func stepKinds(p engine.Plan) []engine.StepKind {
	var out []engine.StepKind
	for _, s := range p.Steps {
		out = append(out, s.Kind)
	}
	return out
}

// TestAnOffCopyOfASkillWhoseStoreFolderIsAPluginIsNotRemoved: the store entry
// of the key is a plugin, or a link to one, so the lock entry is that one's
// and the folder in OFF/ is another copy.
func TestAnOffCopyOfASkillWhoseStoreFolderIsAPluginIsNotRemoved(t *testing.T) {
	const key = "plug"
	single := func(target string) func(e *env) (remove.Plan, error) {
		return func(e *env) (remove.Plan, error) {
			return e.remover().RemoveWithOptions(target, remove.Options{AllowProvider: true})
		}
	}
	ways := map[string]func(e *env) (remove.Plan, error){
		"by key":        single(key),
		"by lock entry": single("lock:plug"),
		"by folder":     single("dir:.agents/skills/OFF/plug"),
		"as a group":    func(e *env) (remove.Plan, error) { return e.remover().RemoveGroup("lock:plug") },
	}
	plugin := func(e *env, dir string) {
		e.h.WriteFile(dir+"/.claude-plugin/plugin.json", `{"name":"plug"}`)
		e.h.WriteFile(dir+"/SKILL.md", graphtest.SkillMD(key, "the plugin"))
	}
	stores := map[string]func(e *env){
		"a plugin folder": func(e *env) { plugin(e, ".agents/skills/plug") },
		"a link to a plugin": func(e *env) {
			plugin(e, ".claude/plugins/plug")
			e.h.Symlink(".agents/skills/plug", "../../.claude/plugins/plug")
		},
		"a link to a provider folder": func(e *env) {
			e.h.WriteFile(".claude/skills/synced/plug/SKILL.md", graphtest.SkillMD(key, "synced"))
			e.h.Symlink(".agents/skills/plug", "../../.claude/skills/synced/plug")
		},
	}
	for name, plan := range ways {
		for store, install := range stores {
			t.Run(name+" with "+store, func(t *testing.T) {
				e := newEnv(t)
				e.h.WriteFile(".agents/skills/OFF/plug/SKILL.md", graphtest.SkillMD(key, "the old copy"))
				e.addEntry(key, "owner/plug", "skills/plug/SKILL.md", e.treeSHA(".agents/skills/OFF/plug"))
				install(e)
				before := e.everything()

				got, err := plan(e)

				if !errors.Is(err, remove.ErrAmbiguous) || len(got.Plan.Steps) != 0 {
					t.Errorf("%v, %v, want ErrAmbiguous and no plan", stepKinds(got.Plan), err)
				}
				e.sameAs(before, "a refused removal")
			})
		}
	}
}

// TestADisabledSkillIsNotRemovedWhileItsKeyIsLinkedOutside: the active skill
// of the key is now a link that leaves the known roots; removing the disabled
// copy, or its parked lock entry, would take the origin from it.
func TestADisabledSkillIsNotRemovedWhileItsKeyIsLinkedOutside(t *testing.T) {
	const key = "linked"
	records := map[string]func(e *env){
		"with a lock entry": func(e *env) {
			e.skill(key)
			e.addEntry(key, "owner/linked", "skills/linked/SKILL.md", e.treeSHA(".agents/skills/linked"))
			e.disableKey(key)
		},
		"without a lock entry": func(e *env) {
			e.skill(key)
			e.disableKey(key)
		},
		"with the entry alone": func(e *env) {
			e.addEntry(key, "owner/linked", "skills/linked/SKILL.md", "1111111111111111111111111111111111111111")
			e.parkEntry(key)
		},
	}
	for record, setup := range records {
		for _, target := range []string{key, "parked:" + key} {
			t.Run(target+" "+record, func(t *testing.T) {
				for name, link := range map[string]func(e *env){
					"a working skill": func(e *env) {
						e.h.WriteFile("dotfiles/linked/SKILL.md", graphtest.SkillMD(key, "the active one"))
						e.h.Symlink(".agents/skills/linked", "../../dotfiles/linked")
					},
					"a target that is not there": func(e *env) {
						e.h.Symlink(".agents/skills/linked", "../../dotfiles/not-mounted")
					},
					"a plugin folder": func(e *env) {
						e.h.WriteFile(".agents/skills/linked/.claude-plugin/plugin.json", `{"name":"linked"}`)
						e.h.WriteFile(".agents/skills/linked/SKILL.md", graphtest.SkillMD(key, "the plugin"))
					},
					"a link to a plugin": func(e *env) {
						e.h.WriteFile(".claude/plugins/linked/.claude-plugin/plugin.json", `{"name":"linked"}`)
						e.h.WriteFile(".claude/plugins/linked/SKILL.md", graphtest.SkillMD(key, "the plugin"))
						e.h.Symlink(".agents/skills/linked", "../../.claude/plugins/linked")
					},
					"a link to a provider folder": func(e *env) {
						e.h.WriteFile(".claude/skills/synced/linked/SKILL.md", graphtest.SkillMD(key, "synced"))
						e.h.Symlink(".agents/skills/linked", "../../.claude/skills/synced/linked")
					},
				} {
					e := newEnv(t)
					setup(e)
					link(e)
					before := e.everything()
					plan, err := e.remover().Remove(target)
					if !errors.Is(err, remove.ErrAmbiguous) || len(plan.Plan.Steps) != 0 {
						t.Errorf("linked to %s: %v, %v, want ErrAmbiguous and no plan", name, stepKinds(plan.Plan), err)
					}
					e.sameAs(before, "a refused removal")
				}

				// Without the link, or with a broken one inside the roots,
				// the removal goes on as before and leaves it alone.
				for name, broken := range map[string]bool{"no link": false, "a broken link": true} {
					e := newEnv(t)
					setup(e)
					var link string
					if broken {
						link = e.h.Symlink(".agents/skills/linked", "gone")
					}
					before := e.everything()
					e.undo(e.apply(e.plan(target)))
					e.sameAs(before, name+": remove and undo")
					if broken && !exists(t, link) {
						t.Errorf("%s: the link is gone", name)
					}
				}
			})
		}
	}
}

// A broken link in the store is no active skill: the copy in OFF/ is removed
// with its lock entry and the link stays.
func TestAnOffCopyBesideABrokenStoreLinkIsStillRemoved(t *testing.T) {
	e := newEnv(t)
	e.h.WriteFile(".agents/skills/OFF/linked/SKILL.md", graphtest.SkillMD("linked", "the old copy"))
	e.addEntry("linked", "owner/linked", "skills/linked/SKILL.md", e.treeSHA(".agents/skills/OFF/linked"))
	link := e.h.Symlink(".agents/skills/linked", "gone")
	before := e.everything()

	plan := e.plan("lock:linked")
	if plan.Preview.LockEntry == nil {
		t.Error("want the lock entry removed with the folder")
	}
	out := e.apply(plan)

	if exists(t, e.h.Path(".agents/skills/OFF/linked")) || !exists(t, link) {
		t.Error("want the folder in OFF/ gone and the link kept")
	}
	e.undo(out)
	e.sameAs(before, "remove and undo")
}

// A link from another agent to the copy in OFF/ does not block removing it
// when the store entry for that key does not exist.
func TestAnAgentLinkToAnOffCopyDoesNotBlockRemoval(t *testing.T) {
	e := newEnv(t)
	e.h.WriteFile(".agents/skills/OFF/linked/SKILL.md", graphtest.SkillMD("linked", "the old copy"))
	e.addEntry("linked", "owner/linked", "skills/linked/SKILL.md", e.treeSHA(".agents/skills/OFF/linked"))
	agentLink := e.h.Symlink(".claude/skills/OFF/linked", "../../../.agents/skills/OFF/linked")
	before := e.everything()

	out := e.apply(e.plan("lock:linked"))
	if exists(t, e.h.Path(".agents/skills/OFF/linked")) || exists(t, agentLink) {
		t.Error("want both the OFF/ folder and the agent link removed")
	}
	e.undo(out)
	e.sameAs(before, "remove and undo")
}

// disableKey parks the store skill of key, with no links, as toggle does.
func (e *env) disableKey(key string) {
	e.t.Helper()
	parked := filepath.Join(e.h.Paths().ParkedDir(), key)
	lock, err := e.lock.Read()
	must(e.t, err)
	entryStep := -1
	b := e.eng.NewBuilder(engine.Meta{Action: "disable"})
	must(e.t, b.Move(filepath.Join(e.h.Paths().StoreDir(), key), parked))
	if slices.ContainsFunc(lock.Entries, func(l domain.LockEntry) bool { return l.Name == key }) {
		entryStep = 1
		must(e.t, b.LockPark(key))
	}
	must(e.t, b.SetEffect(engine.Effect{SetParked: []engine.ParkedEffect{{
		Skill: domain.ParkedSkill{Key: key, Folder: parked, Links: []domain.LinkRecord{}}, EntryStep: entryStep,
	}}}))
	plan, err := b.Build()
	must(e.t, err)
	_, err = e.eng.Apply(context.Background(), plan)
	must(e.t, err)
}
