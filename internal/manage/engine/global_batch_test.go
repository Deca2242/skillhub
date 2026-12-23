package engine_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/manage/engine"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
)

// emptyFixtureLock is a valid version 3 lock with no entries, unknown fields,
// and a trailing newline so tests prove preservation byte for byte.
const emptyFixtureLock = "{\n  \"version\": 3,\n  \"skills\": {},\n  \"dismissed\": {\n    \"old\": true\n  },\n  \"x-extra\": \"keep\"\n}\n"

// existingFixtureLock is a valid version 3 lock carrying a ref entry, a plain
// entry, dismissed state, an unknown field, and a trailing newline.
const existingFixtureLock = "{\n  \"version\": 3,\n  \"skills\": {\n" +
	"    \"alpha\": {\n      \"source\": \"owner/alpha\",\n      \"sourceType\": \"github\",\n      \"ref\": \"v1\",\n      \"skillFolderHash\": \"1111111111111111111111111111111111111111\"\n    },\n" +
	"    \"beta\": {\n      \"source\": \"owner/beta\",\n      \"sourceType\": \"github\",\n      \"skillFolderHash\": \"2222222222222222222222222222222222222222\"\n    }\n" +
	"  },\n  \"dismissed\": {\n    \"old\": true\n  },\n  \"x-extra\": \"keep\"\n}\n"

type batchSkillPaths struct {
	name, staged, store, link, linkTarget string
	raw                                   []byte
}

func globalBatchSetup(t *testing.T, n int, lockData []byte) (*env, []batchSkillPaths) {
	t.Helper()
	e, _ := newEnv(t)
	writeLock(t, e.p, lockData)
	skills := make([]batchSkillPaths, n)
	for i := range n {
		name := fmt.Sprintf("g%02d", i)
		sha := strings.Repeat(fmt.Sprintf("%x", (i%15)+1), 40)
		e.home.WriteFile(fmt.Sprintf(".agents/.skillhub/staging/%s/SKILL.md", name),
			fmt.Sprintf("---\nname: %s\n---\nSkill %s.\n", name, name))
		skills[i] = batchSkillPaths{
			name:       name,
			staged:     e.home.Path(".agents/.skillhub/staging/" + name),
			store:      e.home.Path(".agents/skills/" + name),
			link:       e.home.Path(".claude/skills/" + name),
			linkTarget: "../../.agents/skills/" + name,
			raw:        []byte(fmt.Sprintf(`{"source":"owner/%s","sourceType":"github","skillFolderHash":"%s"}`, name, sha)),
		}
	}
	return e, skills
}

func globalBatchPlan(t *testing.T, eng *engine.Engine, skills []batchSkillPaths) engine.Plan {
	t.Helper()
	b := eng.NewBuilder(engine.Meta{Action: "install", Targets: []string{"claude-code"}})
	managed := make([]domain.ManagedSkill, 0, len(skills))
	for _, sk := range skills {
		must(t, b.Move(sk.staged, sk.store))
		must(t, b.Link(sk.link, sk.linkTarget))
		must(t, b.LockAdd(sk.name, sk.raw))
		managed = append(managed, domain.ManagedSkill{Key: sk.name, Targets: []string{"claude-code"}})
	}
	must(t, b.SetEffect(engine.Effect{SetManaged: managed}))
	plan, err := b.Build()
	must(t, err)
	return plan
}

// globalBatchScenarios adds a global batch install with no lock and its undo
// to the engine crash and failure matrices.
func globalBatchScenarios(out map[string]scenario) {
	out["global batch with no lock"] = scenario{closeAction: "applied", setup: func(t *testing.T) (*env, func(*engine.Engine) error) {
		e, skills := globalBatchSetup(t, 2, nil)
		plan := globalBatchPlan(t, e.engine(), skills)
		return e, func(eng *engine.Engine) error { _, err := eng.Apply(t.Context(), plan); return err }
	}}
	out["undo of global batch with no lock"] = scenario{closeAction: "undone", setup: func(t *testing.T) (*env, func(*engine.Engine) error) {
		e, skills := globalBatchSetup(t, 2, nil)
		applied, err := e.clean().Apply(t.Context(), globalBatchPlan(t, e.clean(), skills))
		must(t, err)
		return e, func(eng *engine.Engine) error { _, err := eng.Undo(t.Context(), applied.SnapshotID); return err }
	}}
}

func TestGlobalBatchInstallAndUndo(t *testing.T) {
	locks := []struct {
		name string
		data []byte
	}{
		{"absent lock", nil},
		{"empty lock", []byte(emptyFixtureLock)},
		{"existing lock", []byte(existingFixtureLock)},
	}
	for _, count := range []int{2, 10} {
		for _, lk := range locks {
			t.Run(fmt.Sprintf("%d skills/%s", count, lk.name), func(t *testing.T) {
				e, skills := globalBatchSetup(t, count, lk.data)
				must(t, os.Remove(e.p.ParkedDir()))
				before := observeWorld(t, e)
				eng := e.engine()
				plan := globalBatchPlan(t, eng, skills)

				out, err := eng.Apply(t.Context(), plan)
				must(t, err)

				// Every skill folder, link and lock entry must exist.
				lock, err := e.lock.Read()
				must(t, err)
				wantNames := make([]string, 0, len(skills)+2)
				if lk.name == "existing lock" {
					wantNames = append(wantNames, "alpha", "beta")
				}
				for _, sk := range skills {
					if _, err := os.Lstat(filepath.Join(sk.store, "SKILL.md")); err != nil {
						t.Errorf("missing installed skill %s: %v", sk.name, err)
					}
					if target, err := os.Readlink(sk.link); err != nil || target != sk.linkTarget {
						t.Errorf("link %s = %q, %v; want %q", sk.name, target, err, sk.linkTarget)
					}
					wantNames = append(wantNames, sk.name)
				}
				gotNames := make([]string, len(lock.Entries))
				for i, en := range lock.Entries {
					gotNames[i] = en.Name
				}
				if !slices.Equal(gotNames, wantNames) {
					t.Errorf("lock entries = %v, want %v", gotNames, wantNames)
				}
				rawLock, err := os.ReadFile(e.p.SkillsLockFile())
				must(t, err)
				if lk.name != "absent lock" {
					if !strings.Contains(string(rawLock), `"dismissed": {`) ||
						!strings.Contains(string(rawLock), `"old": true`) ||
						!strings.Contains(string(rawLock), `"x-extra": "keep"`) ||
						!strings.HasSuffix(string(rawLock), "\n") {
						t.Errorf("lock metadata or trailing newline lost:\n%s", rawLock)
					}
				}
				if lk.name == "existing lock" && !strings.Contains(string(rawLock), `"ref": "v1"`) {
					t.Errorf("alpha ref lost:\n%s", rawLock)
				}
				if recordExists(t, e.p) {
					t.Error("operation left a pending record")
				}

				// Undo restores the world byte for byte.
				_, err = e.clean().Undo(t.Context(), out.SnapshotID)
				must(t, err)
				assertWorld(t, "after undo", observeWorld(t, e), before)
			})
		}
	}
}

func TestGlobalBatchFailureAtThirdOfTenRollsBackEverything(t *testing.T) {
	locks := []struct {
		name string
		data []byte
	}{
		{"absent lock", nil},
		{"empty lock", []byte(emptyFixtureLock)},
		{"existing lock", []byte(existingFixtureLock)},
	}
	failSteps := []struct {
		name   string
		prefix string
	}{
		{"move of 3rd skill", "RenameNoReplace "},
		{"lockAdd of 3rd skill", "Add g02"},
	}
	for _, lk := range locks {
		for _, fs := range failSteps {
			t.Run(lk.name+"/"+fs.name, func(t *testing.T) {
				probe, probeSkills := globalBatchSetup(t, 10, lk.data)
				probe.files.arm(-1, failOnce)
				_, err := probe.engine().Apply(t.Context(), globalBatchPlan(t, probe.engine(), probeSkills))
				must(t, err)
				writes := probe.files.writeLog()
				target := fs.prefix
				if fs.prefix == "RenameNoReplace " {
					target = "RenameNoReplace " + probeSkills[2].staged
				}
				idx := slices.Index(writes, target)
				if idx < 0 {
					t.Fatalf("did not find %q in writes: %q", target, writes)
				}

				e, skills := globalBatchSetup(t, 10, lk.data)
				before := observeWorld(t, e)
				plan := globalBatchPlan(t, e.engine(), skills)
				e.files.arm(idx, failOnce)

				if _, err := e.engine().Apply(t.Context(), plan); !errors.Is(err, errInjected) {
					t.Fatalf("Apply error = %v, want injected failure", err)
				}
				assertWorld(t, "after rollback", observeWorld(t, e), before)
				if recordExists(t, e.p) {
					t.Error("rolled back batch left a record")
				}
				j := journal(t, e)
				if len(j) == 0 || j[len(j)-1].Action != domain.ActionFailed {
					t.Errorf("journal = %+v, want failed line last", j)
				}
			})
		}
	}
}

func TestGlobalBatchUndoKeepsPreexistingAndLaterEntries(t *testing.T) {
	locks := []struct {
		name string
		data []byte
	}{
		{"absent lock", nil},
		{"empty lock", []byte(emptyFixtureLock)},
		{"existing lock", []byte(existingFixtureLock)},
	}
	for _, lk := range locks {
		t.Run(lk.name, func(t *testing.T) {
			e, skills := globalBatchSetup(t, 3, lk.data)
			eng := e.engine()
			out, err := eng.Apply(t.Context(), globalBatchPlan(t, eng, skills))
			must(t, err)

			// Rewrite the lock placing a later entry in another position
			// (at the front of skills) while preserving every batch entry byte.
			lock, err := e.lock.Read()
			must(t, err)
			laterRaw := `{"source":"owner/later","sourceType":"github","skillFolderHash":"9999999999999999999999999999999999999999"}`
			var entries []string
			entries = append(entries, fmt.Sprintf(`    "later": %s`, laterRaw))
			for _, en := range lock.Entries {
				entries = append(entries, fmt.Sprintf(`    %q: %s`, en.Name, string(en.Raw)))
			}
			tail := "\n"
			if lk.name == "absent lock" {
				tail = ""
			}
			rewritten := fmt.Sprintf("{\n  \"version\": 3,\n  \"skills\": {\n%s\n  },\n  \"dismissed\": {}\n}%s",
				strings.Join(entries, ",\n"), tail)
			writeLock(t, e.p, []byte(rewritten))

			_, err = e.clean().Undo(t.Context(), out.SnapshotID)
			must(t, err)

			for _, sk := range skills {
				if _, err := os.Lstat(sk.store); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("batch skill %s still in store: %v", sk.name, err)
				}
				if _, err := os.Lstat(sk.link); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("batch link %s still present: %v", sk.name, err)
				}
				if _, err := os.Lstat(filepath.Join(sk.staged, "SKILL.md")); err != nil {
					t.Errorf("batch skill %s not restored to staging: %v", sk.name, err)
				}
			}
			after, err := e.lock.Read()
			must(t, err)
			wantKeys := []string{"later"}
			if lk.name == "existing lock" {
				wantKeys = []string{"later", "alpha", "beta"}
			}
			gotKeys := make([]string, len(after.Entries))
			for i, en := range after.Entries {
				gotKeys[i] = en.Name
			}
			if !slices.Equal(gotKeys, wantKeys) {
				t.Errorf("lock keys after undo = %v, want %v", gotKeys, wantKeys)
			}
		})
	}
}

func TestGlobalBatchUndoRefusedWhenAnySkillChanged(t *testing.T) {
	cases := map[string]func(t *testing.T, e *env, skills []batchSkillPaths){
		"folder of 2nd skill edited": func(t *testing.T, e *env, skills []batchSkillPaths) {
			must(t, os.WriteFile(filepath.Join(skills[1].store, "SKILL.md"), []byte("edited\n"), 0o644))
		},
		"link of 1st skill changed": func(t *testing.T, e *env, skills []batchSkillPaths) {
			must(t, os.Remove(skills[0].link))
			must(t, os.Symlink("../../other", skills[0].link))
		},
		"lock entry of 3rd skill changed": func(t *testing.T, e *env, skills []batchSkillPaths) {
			data, err := os.ReadFile(e.p.SkillsLockFile())
			must(t, err)
			writeLock(t, e.p, bytes.Replace(data, []byte("owner/g02"), []byte("owner/g02-changed"), 1))
		},
	}
	for name, tamper := range cases {
		t.Run(name, func(t *testing.T) {
			e, skills := globalBatchSetup(t, 3, nil)
			eng := e.engine()
			out, err := eng.Apply(t.Context(), globalBatchPlan(t, eng, skills))
			must(t, err)
			tamper(t, e, skills)
			changed := observeWorld(t, e)

			if _, err := e.clean().Undo(t.Context(), out.SnapshotID); !errors.Is(err, engine.ErrChangedSince) {
				t.Fatalf("Undo error = %v, want ErrChangedSince", err)
			}
			assertWorld(t, "after refused undo", observeWorld(t, e), changed)
			if recordExists(t, e.p) || len(journal(t, e)) != 1 {
				t.Error("refused undo wrote a record or journal line")
			}
		})
	}
}

func TestGlobalBatchLimitIs25(t *testing.T) {
	t.Run("25 succeeds", func(t *testing.T) {
		e, skills := globalBatchSetup(t, 25, nil)
		plan := globalBatchPlan(t, e.engine(), skills)
		if _, err := e.engine().Apply(t.Context(), plan); err != nil {
			t.Fatalf("25-skill batch failed: %v", err)
		}
		lock, err := e.lock.Read()
		must(t, err)
		if len(lock.Entries) != 25 {
			t.Errorf("lock entries = %d, want 25", len(lock.Entries))
		}
	})

	t.Run("26 rejected when building", func(t *testing.T) {
		e, skills := globalBatchSetup(t, 26, nil)
		b := e.engine().NewBuilder(engine.Meta{Action: "install", Targets: []string{"claude-code"}})
		var addErr error
		for _, sk := range skills {
			if err := b.LockAdd(sk.name, sk.raw); err != nil && addErr == nil {
				addErr = err
			}
		}
		if !errors.Is(addErr, engine.ErrInvalidStep) {
			t.Errorf("26th LockAdd error = %v, want ErrInvalidStep", addErr)
		}
		if _, err := b.Build(); !errors.Is(err, engine.ErrInvalidStep) {
			t.Errorf("Build error = %v, want ErrInvalidStep", err)
		}
	})

	t.Run("26 rejected when forged", func(t *testing.T) {
		e, skills := globalBatchSetup(t, 26, nil)
		eng := e.engine()
		plan := globalBatchPlan(t, eng, skills[:25])
		last := plan.Steps[len(plan.Steps)-1]
		extra := engine.Step{
			Kind: engine.StepLockAdd,
			Name: skills[25].name,
			Raw:  skills[25].raw,
			Pre:  []engine.Image{{Entry: skills[25].name, State: engine.StateNoLock}},
			Post: []engine.Image{{Entry: skills[25].name, State: engine.StateEntry, Raw: last.Post[0].Raw}},
		}
		// Match Post.Raw canonically to skills[25].raw.
		extra.Post[0].Raw = skills[25].raw
		plan.Steps = append(plan.Steps, extra)
		plan = reID(t, plan)
		if err := eng.Check(plan); !errors.Is(err, engine.ErrInvalidStep) {
			t.Errorf("Check error = %v, want ErrInvalidStep", err)
		}
		if _, err := eng.Begin(t.Context(), plan); !errors.Is(err, engine.ErrInvalidStep) {
			t.Errorf("Begin error = %v, want ErrInvalidStep", err)
		}
	})
}

func TestGlobalBatchDetectsConcurrentLockChanges(t *testing.T) {
	otherLock := []byte("{\n  \"version\": 3,\n  \"skills\": {\n    \"other\": {\n      \"source\": \"owner/other\",\n      \"sourceType\": \"github\",\n      \"skillFolderHash\": \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\"\n    }\n  },\n  \"dismissed\": {}\n}")
	emptyPlain := []byte("{\n  \"version\": 3,\n  \"skills\": {},\n  \"dismissed\": {}\n}")

	cases := []struct {
		name      string
		startLock []byte
		count     int
		trigger   string // write log prefix after which lock changes
		mutate    func(t *testing.T, e *env)
		wantErr   error
	}{
		{
			name:    "absent lock, empty lock created before step 0",
			count:   2,
			trigger: "WriteFileAtomic ",
			mutate:  func(t *testing.T, e *env) { writeLock(t, e.p, emptyPlain) },
			wantErr: engine.ErrForeignState,
		},
		{
			name:    "absent lock, non-empty lock created before step 0",
			count:   2,
			trigger: "WriteFileAtomic ",
			mutate:  func(t *testing.T, e *env) { writeLock(t, e.p, otherLock) },
			wantErr: engine.ErrForeignState,
		},
		{
			name:    "absent lock, single skill, empty lock created before step 0",
			count:   1,
			trigger: "WriteFileAtomic ",
			mutate:  func(t *testing.T, e *env) { writeLock(t, e.p, emptyPlain) },
			wantErr: engine.ErrForeignState,
		},
		{
			name:    "absent lock, single skill, non-empty lock created before step 0",
			count:   1,
			trigger: "WriteFileAtomic ",
			mutate:  func(t *testing.T, e *env) { writeLock(t, e.p, otherLock) },
			wantErr: engine.ErrForeignState,
		},
		{
			name:    "absent lock, lock deleted between LockAdd 0 and LockAdd 1",
			count:   2,
			trigger: "after-g00-record",
			mutate:  func(t *testing.T, e *env) { writeLock(t, e.p, nil) },
			wantErr: engine.ErrForeignState,
		},
		{
			name:    "absent lock, other entry added between LockAdd 0 and LockAdd 1",
			count:   2,
			trigger: "after-g00-record",
			mutate: func(t *testing.T, e *env) {
				must(t, e.lock.Add("other", []byte(`{"source":"owner/other","sourceType":"github","skillFolderHash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`)))
			},
			wantErr: engine.ErrForeignState,
		},
		{
			name:    "absent lock, first entry modified between LockAdd 0 and LockAdd 1",
			count:   2,
			trigger: "after-g00-record",
			mutate: func(t *testing.T, e *env) {
				data, err := os.ReadFile(e.p.SkillsLockFile())
				must(t, err)
				writeLock(t, e.p, bytes.Replace(data, []byte("owner/g00"), []byte("owner/g00-tampered"), 1))
			},
			wantErr: engine.ErrForeignState,
		},
		{
			name:    "absent lock, dismissed changed between LockAdd 0 and LockAdd 1",
			count:   2,
			trigger: "after-g00-record",
			mutate: func(t *testing.T, e *env) {
				data, err := os.ReadFile(e.p.SkillsLockFile())
				must(t, err)
				writeLock(t, e.p, bytes.Replace(data, []byte(`"dismissed": {}`), []byte(`"dismissed": {"x": true}`), 1))
			},
			wantErr: engine.ErrForeignState,
		},
		{
			name:      "existing lock, other entry added between LockAdd 0 and LockAdd 1",
			startLock: []byte(existingFixtureLock),
			count:     2,
			trigger:   "after-g00-record",
			mutate: func(t *testing.T, e *env) {
				must(t, e.lock.Add("other", []byte(`{"source":"owner/other","sourceType":"github","skillFolderHash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`)))
			},
			wantErr: engine.ErrForeignState,
		},
		{
			name:      "existing lock, alpha modified between LockAdd 0 and LockAdd 1",
			startLock: []byte(existingFixtureLock),
			count:     2,
			trigger:   "after-g00-record",
			mutate: func(t *testing.T, e *env) {
				data, err := os.ReadFile(e.p.SkillsLockFile())
				must(t, err)
				writeLock(t, e.p, bytes.Replace(data, []byte("owner/alpha"), []byte("owner/alpha-tampered"), 1))
			},
			wantErr: engine.ErrForeignState,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, skills := globalBatchSetup(t, tc.count, tc.startLock)
			eng := e.engine()
			plan := globalBatchPlan(t, eng, skills)
			mutated := false
			sawG00 := false
			e.files.afterWrite = func(_ int, line string) {
				if mutated {
					return
				}
				switch tc.trigger {
				case "WriteFileAtomic ":
					if strings.HasPrefix(line, "WriteFileAtomic ") && strings.HasSuffix(line, "operation-v2.json") {
						mutated = true
						tc.mutate(t, e)
					}
				case "after-g00-record":
					if line == "Add g00" {
						sawG00 = true
						return
					}
					if sawG00 && strings.HasPrefix(line, "WriteFileAtomic ") && strings.HasSuffix(line, "operation-v2.json") {
						mutated = true
						tc.mutate(t, e)
					}
				}
			}
			_, err := eng.Apply(t.Context(), plan)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Apply error = %v, want %v", err, tc.wantErr)
			}
			if !recordExists(t, e.p) {
				t.Error("foreign state dropped the record")
			}
		})
	}

	t.Run("absent lock, intruder added after Add g00 during crash is kept while Recover rolls back", func(t *testing.T) {
		e, skills := globalBatchSetup(t, 2, nil)
		eng := e.engine()
		plan := globalBatchPlan(t, eng, skills)
		probe, ps := globalBatchSetup(t, 2, nil)
		probe.files.arm(-1, failOnce)
		_, err := probe.engine().Apply(t.Context(), globalBatchPlan(t, probe.engine(), ps))
		must(t, err)
		writes := probe.files.writeLog()
		idx := slices.Index(writes, "Add g00")
		e.files.arm(idx, crashAfter)
		if _, err := eng.Apply(t.Context(), plan); !errors.Is(err, errInjected) {
			t.Fatalf("Apply error = %v, want injected failure", err)
		}
		must(t, e.lock.Add("intruder", []byte(`{"source":"owner/intruder","sourceType":"github","skillFolderHash":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}`)))

		res, err := e.clean().Recover(t.Context())
		must(t, err)
		if !res.Found || !res.RolledBack {
			t.Fatalf("Recover result = %+v, want Found and RolledBack", res)
		}
		if recordExists(t, e.p) {
			t.Error("recover left the record")
		}
		assertLockKeys(t, e, []string{"intruder"})
		assertBatchUndone(t, skills)
	})

	t.Run("absent lock, intruder added right after Add g00 write returns ErrLockChanged and keeps intruder", func(t *testing.T) {
		e, skills := globalBatchSetup(t, 2, nil)
		eng := e.engine()
		plan := globalBatchPlan(t, eng, skills)
		e.files.afterWrite = func(_ int, line string) {
			if line == "Add g00" {
				e.files.afterWrite = nil
				must(t, e.lock.Add("intruder", []byte(`{"source":"owner/intruder","sourceType":"github","skillFolderHash":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}`)))
			}
		}
		_, err := eng.Apply(t.Context(), plan)
		if !errors.Is(err, ports.ErrLockChanged) {
			t.Fatalf("Apply error = %v, want ErrLockChanged", err)
		}
		if recordExists(t, e.p) {
			t.Error("rolled back batch left the record")
		}
		assertLockKeys(t, e, []string{"intruder"})
		assertBatchUndone(t, skills)
	})
}

func assertLockKeys(t *testing.T, e *env, want []string) {
	t.Helper()
	lock, err := e.lock.Read()
	must(t, err)
	got := make([]string, len(lock.Entries))
	for i, en := range lock.Entries {
		got[i] = en.Name
	}
	if !slices.Equal(got, want) {
		t.Errorf("lock keys = %v, want %v", got, want)
	}
}

func assertBatchUndone(t *testing.T, skills []batchSkillPaths) {
	t.Helper()
	for _, sk := range skills {
		if _, err := os.Lstat(sk.store); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("skill %s still in store: %v", sk.name, err)
		}
		if _, err := os.Lstat(sk.link); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("link %s still present: %v", sk.name, err)
		}
		if _, err := os.Lstat(filepath.Join(sk.staged, "SKILL.md")); err != nil {
			t.Errorf("skill %s not restored to staging: %v", sk.name, err)
		}
	}
}

// lockWithOrder writes a valid version 3 lock with the given entries in order.
func lockWithOrder(t *testing.T, e *env, entries [][2]string) {
	t.Helper()
	parts := make([]string, len(entries))
	for i, kv := range entries {
		parts[i] = fmt.Sprintf("    %q: %s", kv[0], kv[1])
	}
	body := "{\n  \"version\": 3,\n  \"skills\": {\n" + strings.Join(parts, ",\n") + "\n  },\n  \"dismissed\": {}\n}"
	writeLock(t, e.p, []byte(body))
}

// TestSingleSkillExistingLockAllowsUnrelatedEntryBeforeLockAdd verifies that
// single-skill installs keep HEAD's behavior: an unrelated entry added to an
// existing lock between Begin and LockAdd does not stop the install and both
// entries survive.
func TestSingleSkillExistingLockAllowsUnrelatedEntryBeforeLockAdd(t *testing.T) {
	e, skills := globalBatchSetup(t, 1, []byte(existingFixtureLock))
	eng := e.engine()
	plan := globalBatchPlan(t, eng, skills)
	otherRaw := `{"source":"owner/other","sourceType":"github","skillFolderHash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`
	mutated := false
	var wantOther []byte
	e.files.afterWrite = func(_ int, line string) {
		if !mutated && strings.HasPrefix(line, "WriteFileAtomic ") && strings.HasSuffix(line, "operation-v2.json") {
			mutated = true
			must(t, e.lock.Add("other", []byte(otherRaw)))
			lk, err := e.lock.Read()
			must(t, err)
			for _, en := range lk.Entries {
				if en.Name == "other" {
					wantOther = en.Raw
				}
			}
		}
	}
	if _, err := eng.Apply(t.Context(), plan); err != nil {
		t.Fatalf("single-skill Apply failed: %v", err)
	}
	if !mutated {
		t.Fatal("test did not inject the unrelated entry")
	}
	assertLockKeys(t, e, []string{"alpha", "beta", "other", "g00"})
	lock, err := e.lock.Read()
	must(t, err)
	for _, en := range lock.Entries {
		if en.Name == "other" && !bytes.Equal(en.Raw, wantOther) {
			t.Errorf("other entry = %s, want %s", en.Raw, wantOther)
		}
	}
}

func TestRecoverWithIntruderInCreatedLock(t *testing.T) {
	intruderRaw := `{"source":"owner/intruder","sourceType":"github","skillFolderHash":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}`

	crashAfterLastAdd := func(t *testing.T, count int) (*env, []batchSkillPaths) {
		t.Helper()
		probe, ps := globalBatchSetup(t, count, nil)
		probe.files.arm(-1, failOnce)
		_, err := probe.engine().Apply(t.Context(), globalBatchPlan(t, probe.engine(), ps))
		must(t, err)
		lastName := fmt.Sprintf("g%02d", count-1)
		idx := slices.Index(probe.files.writeLog(), "Add "+lastName)
		if idx < 0 {
			t.Fatalf("missing Add %s in %q", lastName, probe.files.writeLog())
		}
		e, skills := globalBatchSetup(t, count, nil)
		plan := globalBatchPlan(t, e.engine(), skills)
		e.files.arm(idx, crashAfter)
		if _, err := e.engine().Apply(t.Context(), plan); !errors.Is(err, errInjected) {
			t.Fatalf("Apply error = %v, want injected failure", err)
		}
		return e, skills
	}

	plantIntruder := func(t *testing.T, e *env, skills []batchSkillPaths, before bool) {
		t.Helper()
		entries := make([][2]string, 0, len(skills)+1)
		if before {
			entries = append(entries, [2]string{"intruder", intruderRaw})
		}
		for _, sk := range skills {
			entries = append(entries, [2]string{sk.name, string(sk.raw)})
		}
		if !before {
			entries = append(entries, [2]string{"intruder", intruderRaw})
		}
		lockWithOrder(t, e, entries)
	}

	for _, count := range []int{1, 2} {
		for _, pos := range []struct {
			name   string
			before bool
		}{
			{"before ours", true},
			{"after ours", false},
		} {
			t.Run(fmt.Sprintf("%d skill(s) intruder %s", count, pos.name), func(t *testing.T) {
				e, skills := crashAfterLastAdd(t, count)
				plantIntruder(t, e, skills, pos.before)

				res, err := e.clean().Recover(t.Context())
				must(t, err)
				if !res.Found || !res.RolledBack {
					t.Fatalf("Recover result = %+v, want Found and RolledBack", res)
				}
				if recordExists(t, e.p) {
					t.Error("recover left the record")
				}
				assertLockKeys(t, e, []string{"intruder"})
				assertBatchUndone(t, skills)
			})
		}
	}

	t.Run("modified own entry still refused without touching anything", func(t *testing.T) {
		e, skills := crashAfterLastAdd(t, 2)
		tampered := strings.Replace(string(skills[0].raw), "owner/g00", "owner/g00-edited", 1)
		lockWithOrder(t, e, [][2]string{
			{"intruder", intruderRaw},
			{skills[0].name, tampered},
			{skills[1].name, string(skills[1].raw)},
		})
		stopped := observeWorld(t, e)

		if _, err := e.clean().Recover(t.Context()); !errors.Is(err, engine.ErrForeignState) {
			t.Fatalf("Recover error = %v, want ErrForeignState", err)
		}
		assertWorld(t, "after refused recover", observeWorld(t, e), stopped)
		if !recordExists(t, e.p) {
			t.Error("refused recover dropped the record")
		}
	})

	t.Run("interrupted recover with intruder converges at every write", func(t *testing.T) {
		probe, pskills := crashAfterLastAdd(t, 2)
		plantIntruder(t, probe, pskills, true)
		probe.files.arm(-1, failOnce)
		_, err := probe.engine().Recover(t.Context())
		must(t, err)
		recWrites := probe.files.writeLog()
		if len(recWrites) < 4 {
			t.Fatalf("expected at least 4 recover writes, got %q", recWrites)
		}
		for m := range recWrites {
			for _, mode := range []faultMode{crashBefore, crashAfter} {
				t.Run(fmt.Sprintf("%s %s", recWrites[m], mode), func(t *testing.T) {
					e, skills := crashAfterLastAdd(t, 2)
					plantIntruder(t, e, skills, true)
					e.files.arm(m, mode)
					if _, err := e.engine().Recover(t.Context()); !errors.Is(err, errInjected) {
						t.Fatalf("first recover error = %v, want injected failure", err)
					}
					hadRecord := recordExists(t, e.p)
					res, err := e.clean().Recover(t.Context())
					must(t, err)
					if res.Found != hadRecord || (hadRecord && !res.RolledBack) {
						t.Fatalf("second recover = %+v (hadRecord=%t), want Found=%t and RolledBack when found", res, hadRecord, hadRecord)
					}
					if recordExists(t, e.p) {
						t.Error("second recover left the record")
					}
					assertLockKeys(t, e, []string{"intruder"})
					assertBatchUndone(t, skills)
				})
			}
		}
	})

	t.Run("single skill with symlink lock keeps the symlink", func(t *testing.T) {
		e, skills := crashAfterLastAdd(t, 1)
		target := filepath.Join(e.home.Root(), "shared-lock.json")
		data, err := os.ReadFile(e.p.SkillsLockFile())
		must(t, err)
		must(t, os.WriteFile(target, data, 0o644))
		must(t, os.Remove(e.p.SkillsLockFile()))
		must(t, os.Symlink(target, e.p.SkillsLockFile()))

		res, err := e.clean().Recover(t.Context())
		must(t, err)
		if !res.Found || !res.RolledBack {
			t.Fatalf("Recover result = %+v, want Found and RolledBack", res)
		}
		info, err := os.Lstat(e.p.SkillsLockFile())
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("lock symlink was lost: info=%v err=%v", info, err)
		}
		if got, err := os.Readlink(e.p.SkillsLockFile()); err != nil || got != target {
			t.Errorf("symlink target = %q, %v; want %q", got, err, target)
		}
		assertLockKeys(t, e, []string{})
		assertBatchUndone(t, skills)
		if recordExists(t, e.p) {
			t.Error("recover left the record")
		}
	})

	t.Run("single skill with non-exact empty lock keeps the lock", func(t *testing.T) {
		e, skills := crashAfterLastAdd(t, 1)
		writeLock(t, e.p, []byte(emptyFixtureLock))

		res, err := e.clean().Recover(t.Context())
		must(t, err)
		if !res.Found || !res.RolledBack {
			t.Fatalf("Recover result = %+v, want Found and RolledBack", res)
		}
		got, err := os.ReadFile(e.p.SkillsLockFile())
		must(t, err)
		if string(got) != emptyFixtureLock {
			t.Errorf("lock bytes changed:\n%s\nwant:\n%s", got, emptyFixtureLock)
		}
		assertBatchUndone(t, skills)
		if recordExists(t, e.p) {
			t.Error("recover left the record")
		}
	})
}

func TestSingleSkillInstallPlanIDAndRecordUnchanged(t *testing.T) {
	const sha = "3333333333333333333333333333333333333333"
	raw := []byte(`{"source":"owner/gamma","sourceType":"github","skillFolderHash":"3333333333333333333333333333333333333333"}`)
	makePlan := func(preState engine.ImageState, lockSHA string) engine.Plan {
		p := engine.Plan{
			Meta:        engine.Meta{Action: "install", Targets: []string{"claude-code"}, Source: "owner/gamma"},
			LockSHA:     lockSHA,
			TouchesLock: true,
			Steps: []engine.Step{
				{
					Kind: engine.StepMove,
					Src:  "/h/.agents/.skillhub/staging/gamma",
					Dst:  "/h/.agents/skills/gamma",
					Pre: []engine.Image{
						{Path: "/h/.agents/.skillhub/staging/gamma", State: engine.StateTree, TreeSHA: sha},
						{Path: "/h/.agents/skills/gamma", State: engine.StateAbsent},
					},
					Post: []engine.Image{
						{Path: "/h/.agents/.skillhub/staging/gamma", State: engine.StateAbsent},
						{Path: "/h/.agents/skills/gamma", State: engine.StateTree, TreeSHA: sha},
					},
				},
				{
					Kind:   engine.StepLink,
					Path:   "/h/.claude/skills/gamma",
					Target: "../../.agents/skills/gamma",
					Pre:    []engine.Image{{Path: "/h/.claude/skills/gamma", State: engine.StateAbsent}},
					Post:   []engine.Image{{Path: "/h/.claude/skills/gamma", State: engine.StateLink, Target: "../../.agents/skills/gamma"}},
				},
				{
					Kind: engine.StepLockAdd,
					Name: "gamma",
					Raw:  raw,
					Pre:  []engine.Image{{Entry: "gamma", State: preState}},
					Post: []engine.Image{{Entry: "gamma", State: engine.StateEntry, Raw: raw}},
				},
			},
			Effect: engine.Effect{SetManaged: []domain.ManagedSkill{{Key: "gamma", Targets: []string{"claude-code"}}}},
		}
		id, err := p.ComputeID()
		must(t, err)
		p.ID = id
		return p
	}

	cases := []struct {
		name     string
		preState engine.ImageState
		lockSHA  string
		wantID   string
		wantJSON string
	}{
		{
			name:     "no lock",
			preState: engine.StateNoLock,
			lockSHA:  "",
			wantID:   "f2570f2e7a478891a175ee22df16e6c3b3f8c25aa70960ad3435031cba74e97b",
			wantJSON: `{
  "format": "skillhub.operation",
  "version": 2,
  "plan_id": "f2570f2e7a478891a175ee22df16e6c3b3f8c25aa70960ad3435031cba74e97b",
  "plan": {
    "id": "f2570f2e7a478891a175ee22df16e6c3b3f8c25aa70960ad3435031cba74e97b",
    "action": "install",
    "targets": [
      "claude-code"
    ],
    "source": "owner/gamma",
    "touches_lock": true,
    "steps": [
      {
        "kind": "move",
        "src": "/h/.agents/.skillhub/staging/gamma",
        "dst": "/h/.agents/skills/gamma",
        "pre": [
          {
            "path": "/h/.agents/.skillhub/staging/gamma",
            "state": "tree",
            "tree_sha": "3333333333333333333333333333333333333333"
          },
          {
            "path": "/h/.agents/skills/gamma",
            "state": "absent"
          }
        ],
        "post": [
          {
            "path": "/h/.agents/.skillhub/staging/gamma",
            "state": "absent"
          },
          {
            "path": "/h/.agents/skills/gamma",
            "state": "tree",
            "tree_sha": "3333333333333333333333333333333333333333"
          }
        ]
      },
      {
        "kind": "link",
        "path": "/h/.claude/skills/gamma",
        "target": "../../.agents/skills/gamma",
        "pre": [
          {
            "path": "/h/.claude/skills/gamma",
            "state": "absent"
          }
        ],
        "post": [
          {
            "path": "/h/.claude/skills/gamma",
            "state": "link",
            "target": "../../.agents/skills/gamma"
          }
        ]
      },
      {
        "kind": "lockAdd",
        "name": "gamma",
        "raw": "eyJzb3VyY2UiOiJvd25lci9nYW1tYSIsInNvdXJjZVR5cGUiOiJnaXRodWIiLCJza2lsbEZvbGRlckhhc2giOiIzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzIn0=",
        "pre": [
          {
            "entry": "gamma",
            "state": "no-lock"
          }
        ],
        "post": [
          {
            "entry": "gamma",
            "state": "entry",
            "raw": "eyJzb3VyY2UiOiJvd25lci9nYW1tYSIsInNvdXJjZVR5cGUiOiJnaXRodWIiLCJza2lsbEZvbGRlckhhc2giOiIzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzIn0="
          }
        ]
      }
    ],
    "effect": {
      "set_managed": [
        {
          "key": "gamma",
          "targets": [
            "claude-code"
          ]
        }
      ]
    }
  },
  "snapshot_id": "op-20261122T100000.000000000Z-abcdef123456",
  "snapshot_sha": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "started_at": "0001-01-01T00:00:00Z",
  "last_completed": -1
}`,
		},
		{
			name:     "existing lock",
			preState: engine.StateAbsent,
			lockSHA:  strings.Repeat("2", 64),
			wantID:   "8f1b6f22fd8aad4a88452d86637cf7867e6866d1552a3a6e0e358b74df702b86",
			wantJSON: `{
  "format": "skillhub.operation",
  "version": 2,
  "plan_id": "8f1b6f22fd8aad4a88452d86637cf7867e6866d1552a3a6e0e358b74df702b86",
  "plan": {
    "id": "8f1b6f22fd8aad4a88452d86637cf7867e6866d1552a3a6e0e358b74df702b86",
    "action": "install",
    "targets": [
      "claude-code"
    ],
    "source": "owner/gamma",
    "lock_sha": "2222222222222222222222222222222222222222222222222222222222222222",
    "touches_lock": true,
    "steps": [
      {
        "kind": "move",
        "src": "/h/.agents/.skillhub/staging/gamma",
        "dst": "/h/.agents/skills/gamma",
        "pre": [
          {
            "path": "/h/.agents/.skillhub/staging/gamma",
            "state": "tree",
            "tree_sha": "3333333333333333333333333333333333333333"
          },
          {
            "path": "/h/.agents/skills/gamma",
            "state": "absent"
          }
        ],
        "post": [
          {
            "path": "/h/.agents/.skillhub/staging/gamma",
            "state": "absent"
          },
          {
            "path": "/h/.agents/skills/gamma",
            "state": "tree",
            "tree_sha": "3333333333333333333333333333333333333333"
          }
        ]
      },
      {
        "kind": "link",
        "path": "/h/.claude/skills/gamma",
        "target": "../../.agents/skills/gamma",
        "pre": [
          {
            "path": "/h/.claude/skills/gamma",
            "state": "absent"
          }
        ],
        "post": [
          {
            "path": "/h/.claude/skills/gamma",
            "state": "link",
            "target": "../../.agents/skills/gamma"
          }
        ]
      },
      {
        "kind": "lockAdd",
        "name": "gamma",
        "raw": "eyJzb3VyY2UiOiJvd25lci9nYW1tYSIsInNvdXJjZVR5cGUiOiJnaXRodWIiLCJza2lsbEZvbGRlckhhc2giOiIzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzIn0=",
        "pre": [
          {
            "entry": "gamma",
            "state": "absent"
          }
        ],
        "post": [
          {
            "entry": "gamma",
            "state": "entry",
            "raw": "eyJzb3VyY2UiOiJvd25lci9nYW1tYSIsInNvdXJjZVR5cGUiOiJnaXRodWIiLCJza2lsbEZvbGRlckhhc2giOiIzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzIn0="
          }
        ]
      }
    ],
    "effect": {
      "set_managed": [
        {
          "key": "gamma",
          "targets": [
            "claude-code"
          ]
        }
      ]
    }
  },
  "snapshot_id": "op-20261122T100000.000000000Z-abcdef123456",
  "snapshot_sha": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "started_at": "0001-01-01T00:00:00Z",
  "last_completed": -1
}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := makePlan(tc.preState, tc.lockSHA)
			rec := engine.Record{
				Format:        "skillhub.operation",
				Version:       2,
				PlanID:        p.ID,
				Plan:          p,
				SnapshotID:    "op-20261122T100000.000000000Z-abcdef123456",
				SnapshotSHA:   strings.Repeat("a", 64),
				LastCompleted: -1,
			}
			data, err := json.MarshalIndent(rec, "", "  ")
			must(t, err)
			if tc.wantID != "PENDING_CAPTURE" && p.ID != tc.wantID {
				t.Errorf("plan ID = %s, want %s", p.ID, tc.wantID)
			}
			if tc.wantJSON != "" && string(data) != tc.wantJSON {
				t.Errorf("record JSON changed:\n%s\nwant:\n%s", data, tc.wantJSON)
			}
		})
	}
}
