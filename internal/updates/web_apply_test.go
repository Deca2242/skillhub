package updates_test

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
	"github.com/Deca2242/skillhub/internal/updates"
)

const (
	tasteTarget  = "lock:ui-taste"
	tasteOldURL  = siteURL + "/old/ui-taste/SKILL.md"
	lockedAt     = `"2026-01-02T00:00:00.000Z"`
	appliedStamp = `"2026-11-21T10:00:00.000Z"` // t0, the fixture's clock.
)

// offline is a website that must not be consulted: an approved candidate is
// applied, undone and recovered from what is on disk.
type offline struct{ t *testing.T }

func (o offline) Open(context.Context, string, string) (updates.WebSite, error) {
	o.t.Error("the website was consulted")
	return nil, errInjected
}

func (o offline) Installed(string, map[string][]byte) bool {
	o.t.Error("the website provider was consulted")
	return false
}

// goOffline rebuilds the service, in this and every later process, over a
// website that fails the test when called.
func (w webFixture) goOffline() {
	w.t.Helper()
	w.extend = func(d *updates.Deps) { d.Web = offline{t: w.t} }
	w.svc = w.service()
}

// tasteLock is a lock with the web entry between two others, with a ref,
// keys skillhub does not know and characters encoding/json would escape.
func tasteLock(digest string) string {
	neighbor := func(name string) string {
		return `    "` + name + `": {
      "source": "acme/skills",
      "sourceType": "github",
      "skillFolderHash": "1111111111111111111111111111111111111111",
      "updatedAt": ` + lockedAt + `
    }`
	}
	return `{
  "version": 3,
  "skills": {
` + neighbor("before") + `,
    "ui-taste": {
      "source": "uizze.sh",
      "sourceType": "well-known",
      "sourceUrl": "` + tasteOldURL + `",
      "ref": "v1",
      "skillFolderHash": "",
      "sourceBaseUrl": "` + siteURL + `",
      "wellKnownDigest": "` + digest + `",
      "note<&>": "q&a <b>",
      "installedAt": "2026-01-01T00:00:00.000Z",
      "updatedAt": ` + lockedAt + `
    },
` + neighbor("after") + `
  },
  "dismissed": {
    "findSkillsPrompt": true
  }
}
`
}

// appliedWebLock is lock with the only three values an apply of c changes.
func appliedWebLock(t *testing.T, lock string, c domain.UpdateCandidate) string {
	t.Helper()
	i := strings.Index(lock, `"ui-taste": {`)
	end := i + strings.Index(lock[i:], "\n    }")
	entry := lock[i:end]
	for _, r := range [][2]string{
		{c.Web.FromDigest, c.Web.ToDigest},
		{tasteOldURL, c.Web.SourceURL},
		{`"updatedAt": ` + lockedAt, `"updatedAt": ` + appliedStamp},
	} {
		if !strings.Contains(entry, r[0]) {
			t.Fatalf("the entry has no %s", r[0])
		}
		entry = strings.Replace(entry, r[0], r[1], 1)
	}
	return lock[:i] + entry + lock[end:]
}

func (w webFixture) tasteFolder() string { return filepath.Join(w.p.StoreDir(), "ui-taste") }

// stagedTaste installs v1 of ui-taste, with local appended to its SKILL.md,
// publishes v2, checks, and takes the website away.
func stagedTaste(t *testing.T, local string) (webFixture, domain.UpdateCandidate) {
	t.Helper()
	w := newWebFixture(t)
	w.installSkill("ui-taste", map[string]string{"SKILL.md": tasteV1 + local})
	w.home.WriteFile(".agents/.skill-lock.json", tasteLock(digestOf(tasteV1)))
	w.serveV2(map[string]string{"ui-taste": tasteV2})
	c := w.pending(w.check(), "ui-taste")
	w.goOffline()
	return w, c
}

func (w webFixture) assertInstalled(c domain.UpdateCandidate, lock, when string) {
	w.t.Helper()
	if got := hashOf(w.t, w.tasteFolder()); got != c.ToSHA {
		w.t.Fatalf("%s: folder is %s, want %s", when, got, c.ToSHA)
	}
	if got, want := w.lockBytes(), appliedWebLock(w.t, lock, c); got != want {
		w.t.Fatalf("%s: lock\n got: %s\nwant: %s", when, got, want)
	}
}

func TestApplyOfAWebSkill(t *testing.T) {
	w, c := stagedTaste(t, "")
	lock := w.lockBytes()

	res, err := w.svc.Apply(t.Context(), approval(c))
	if err != nil || res.Outcome != updates.OutcomeApplied || res.Target != tasteTarget || res.SnapshotID == "" {
		t.Fatalf("Apply = %+v, %v", res, err)
	}

	w.assertInstalled(c, lock, "after apply")
	if _, ok := w.operation(); ok {
		t.Error("the operation record stayed")
	}
	st := w.persisted()
	if got := w.candidate(c.ID).State; got != domain.CandidateApplied || st.Results[tasteTarget].State != domain.StateUpToDate {
		t.Errorf("state = %s, result %+v", got, st.Results[tasteTarget])
	}
	j := w.journal()
	if last := j[len(j)-1]; last.Action != domain.ActionApplied || last.FromSHA != c.FromSHA ||
		last.ToSHA != c.ToSHA || last.SnapshotID != res.SnapshotID {
		t.Errorf("journal = %+v", last)
	}
	snaps, err := w.svc.Snapshots(tasteTarget)
	if err != nil || len(snaps) != 1 || snaps[0].Keep {
		t.Errorf("snapshots = %+v, %v", snaps, err)
	}
}

// An apply over the well-known lock fixture changes nothing in the entry but the
// three values of the new version.
func TestApplyOfAWebSkillKeepsTheEntryOfNpxSkills(t *testing.T) {
	data, err := os.ReadFile("../adapters/skillslock/testdata/lock-well-known.json")
	if err != nil {
		t.Fatal(err)
	}
	const published = "sha256:2d434533f48272256b0cc82ef373d04fb12060ed1a004997719336d6cf1cd814"
	lock := strings.Replace(string(data), published, digestOf(tasteV1), 1)
	w := newWebFixture(t)
	w.installSkill("ui-taste", map[string]string{"SKILL.md": tasteV1})
	w.home.WriteFile(".agents/.skill-lock.json", lock)
	w.serveV2(map[string]string{"ui-taste": tasteV2})
	c := w.pending(w.check(), "ui-taste")
	w.goOffline()

	if _, err := w.svc.Apply(t.Context(), approval(c)); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	want := strings.Replace(lock, digestOf(tasteV1), digestOf(tasteV2), 1)
	want = strings.Replace(want, "\"wellKnownDigest\": \""+digestOf(tasteV2)+"\",\n      \"installedAt\": \"2026-11-22T10:00:00.000Z\",\n      \"updatedAt\": \"2026-11-22T10:00:00.000Z\"",
		"\"wellKnownDigest\": \""+digestOf(tasteV2)+"\",\n      \"installedAt\": \"2026-11-22T10:00:00.000Z\",\n      \"updatedAt\": "+appliedStamp, 1)
	if got := w.lockBytes(); got != want {
		t.Errorf("lock\n got: %s\nwant: %s", got, want)
	}
}

func TestApplyAndUndoOfAnOldFormatWebSkill(t *testing.T) {
	w := newWebFixture(t)
	w.installSkill("ui-taste", map[string]string{"SKILL.md": tasteV1, "notes.md": "v1\n", "gone.md": "x\n"})
	w.home.WriteFile(".agents/.skill-lock.json", tasteLock(oldDigest("SKILL.md", tasteV1, "gone.md", "x\n", "notes.md", "v1\n")))
	w.serveOld(map[string]map[string]string{"ui-taste": {"SKILL.md": tasteV1, "notes.md": "v2\n"}})
	c := w.pending(w.check(), "ui-taste")
	w.goOffline()
	lock, before := w.lockBytes(), w.agentsTree()

	if _, err := w.svc.Apply(t.Context(), approval(c)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	w.assertInstalled(c, lock, "after apply")

	res, err := w.svc.Undo(t.Context(), updates.UndoRequest{Target: tasteTarget})
	if err != nil || res.Changed {
		t.Fatalf("Undo = %+v, %v", res, err)
	}
	w.assertAgentsTree(before, "after undo")
}

// An edited folder is applied only one by one, and its copy is kept.
func TestApplyOfAnEditedWebSkillKeepsTheEdit(t *testing.T) {
	w, c := stagedTaste(t, "mine\n")
	before := w.agentsTree()

	if got := w.svc.ApplyAll(t.Context(), []updates.Approval{approval(c)}); got[0].Outcome != updates.OutcomeExcluded {
		t.Fatalf("ApplyAll = %+v", got)
	}
	if _, err := w.svc.Apply(t.Context(), approval(c)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	w.assertInstalled(c, tasteLock(digestOf(tasteV1)), "after apply")
	if snaps, err := w.svc.Snapshots(tasteTarget); err != nil || len(snaps) != 1 || !snaps[0].Keep {
		t.Errorf("snapshots = %+v, %v; want one kept", snaps, err)
	}

	if _, err := w.svc.Undo(t.Context(), updates.UndoRequest{Target: tasteTarget}); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	w.assertAgentsTree(before, "after undo")
}

func TestApplyOfAWebSkillRefusesWhatChanged(t *testing.T) {
	rewrite := func(old, next string) func(webFixture, domain.UpdateCandidate) {
		return func(w webFixture, _ domain.UpdateCandidate) {
			w.home.WriteFile(".agents/.skill-lock.json", strings.Replace(w.lockBytes(), old, next, 1))
		}
	}
	write := func(path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		name   string
		change func(webFixture, domain.UpdateCandidate)
		want   error
	}{
		{"staging tampered", func(_ webFixture, c domain.UpdateCandidate) {
			write(filepath.Join(c.StagedPath, "SKILL.md"), "other\n")
		}, updates.ErrStagedChanged},
		{"folder edited after the review", func(w webFixture, _ domain.UpdateCandidate) {
			write(filepath.Join(w.tasteFolder(), "SKILL.md"), tasteV1+"late\n")
		}, updates.ErrInstalledChanged},
		{"lock records another digest", rewrite(digestOf(tasteV1), digestOf("another")), updates.ErrLockEntryChanged},
		{"lock entry is of another kind", rewrite(`"well-known"`, `"gitlab"`), updates.ErrLockEntryChanged},
		{"lock entry records a hash", rewrite(`"skillFolderHash": ""`, `"skillFolderHash": "22"`), updates.ErrLockEntryChanged},
		{"lock entry is of another site", rewrite(`"sourceBaseUrl": "https://`, `"sourceBaseUrl": "https://other.`), updates.ErrLockEntryChanged},
		{"lock entry ref changed", rewrite(`"v1"`, `"v2"`), updates.ErrLockEntryChanged},
		{"skill removed from the lock", rewrite(`"ui-taste": {`, `"renamed": {`), updates.ErrLockEntryChanged},
		{"skill disabled", func(w webFixture, _ domain.UpdateCandidate) {
			off := filepath.Join(w.p.StoreDir(), "OFF")
			if err := os.MkdirAll(off, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(w.tasteFolder(), filepath.Join(off, "ui-taste")); err != nil {
				t.Fatal(err)
			}
		}, updates.ErrNotUpdatable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w, c := stagedTaste(t, "")
			tt.change(w, c)
			before := w.agentsTree()

			res, err := w.svc.Apply(t.Context(), approval(c))

			if res.Outcome != updates.OutcomeRejected || !errors.Is(err, tt.want) {
				t.Errorf("Apply = %+v, %v; want rejected with %v", res, err, tt.want)
			}
			w.assertAgentsTree(before, "after a rejected apply")
			if _, ok := w.operation(); ok || w.candidate(c.ID).State != domain.CandidatePending {
				t.Errorf("operation %v, candidate %s", ok, w.candidate(c.ID).State)
			}
		})
	}
}

// npx skills writes the whole lock with no lock of its own, right between
// the revalidation and the swap.
func TestApplyOfAWebSkillWhileNpxSkillsWritesTheLock(t *testing.T) {
	for _, tt := range []struct {
		name, old, next string
		want            error
	}{
		{"another entry", "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222", nil},
		{"this entry", "q&a <b>", "rewritten", updates.ErrLockEntryChanged},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w, c := stagedTaste(t, "")
			folder := hashOf(t, w.tasteFolder())
			changed := strings.Replace(w.lockBytes(), tt.old, tt.next, 1)
			w.lock.reads = 0
			w.lock.beforeRead = func(n int) {
				if n == 2 {
					w.home.WriteFile(".agents/.skill-lock.json", changed)
				}
			}

			_, err := w.svc.Apply(t.Context(), approval(c))

			if !errors.Is(err, tt.want) {
				t.Fatalf("Apply = %v, want %v", err, tt.want)
			}
			if tt.want == nil {
				w.assertInstalled(c, changed, "after apply")
				return
			}
			if got := hashOf(t, w.tasteFolder()); got != folder || w.lockBytes() != changed {
				t.Errorf("folder %s, lock %s", got, w.lockBytes())
			}
		})
	}
}

// The new entry is in the lock and the folder is the old one, or the other
// way around: recover puts both back.
func TestRecoverOfAWebApplyInterruptedAfterTheLockWrite(t *testing.T) {
	w, c := stagedTaste(t, "")
	before := w.agentsTree()
	w.trip.armAfter("Lock.UpdateEntry.done", true)
	if !interrupted(func() { _, _ = w.svc.Apply(context.Background(), approval(c)) }) {
		t.Fatal("the apply was not interrupted after the lock write")
	}
	w.reopen()

	res, err := w.svc.Recover(t.Context())

	if err != nil || !res.Restored || res.Detail != "" {
		t.Fatalf("Recover = %+v, %v", res, err)
	}
	w.assertAgentsTree(before, "after recover")
}

func TestRecoverOfAWebApplyLeavesAnotherToolsEntry(t *testing.T) {
	w, c := stagedTaste(t, "")
	before := hashOf(t, w.tasteFolder())
	w.trip.armAfter("Lock.UpdateEntry.done", true)
	if !interrupted(func() { _, _ = w.svc.Apply(context.Background(), approval(c)) }) {
		t.Fatal("the apply was not interrupted after the lock write")
	}
	w.reopen()
	theirs := strings.Replace(w.lockBytes(), c.Web.ToDigest, digestOf("theirs"), 1)
	w.home.WriteFile(".agents/.skill-lock.json", theirs)

	res, err := w.svc.Recover(t.Context())

	if err != nil || res.Detail == "" || w.lockBytes() != theirs || hashOf(t, w.tasteFolder()) != before {
		t.Errorf("Recover = %+v, %v; lock %s", res, err, w.lockBytes())
	}
}

// Every call of an apply fails, or the process dies right before it.
func TestApplyOfAWebSkillBrokenAtEveryStep(t *testing.T) {
	for _, interrupt := range []bool{false, true} {
		t.Run(map[bool]string{false: "failure", true: "interruption"}[interrupt], func(t *testing.T) {
			recovered, finished := 0, false
			for at := 1; !finished; at++ {
				w, c := stagedTaste(t, "")
				before, lock := w.agentsTree(), w.lockBytes()
				w.trip.arm(at, interrupt)

				var err error
				killed := interrupted(func() { _, err = w.svc.Apply(context.Background(), approval(c)) })

				reached := w.trip.count() >= at
				step := "end"
				if reached {
					step = w.trip.ops[at-1]
				}
				finished = !reached
				w.reopen()
				if _, ok := w.operation(); ok {
					if _, err := w.svc.Recover(t.Context()); err != nil {
						t.Fatalf("Recover after %d (%s): %v", at, step, err)
					}
					recovered++
					w.assertAgentsTree(before, "recover after "+step)
				} else if !maps.Equal(w.agentsTree(), before) {
					w.assertInstalled(c, lock, "no record after "+step)
				} else if !killed && err == nil {
					t.Fatalf("%s: success that changed nothing", step)
				}
				if _, ok := w.operation(); ok {
					t.Fatalf("%s: the record stayed", step)
				}
				// Whatever happened, the candidate is applied or applies again.
				if w.candidate(c.ID).State == domain.CandidatePending {
					if _, err := w.svc.Apply(t.Context(), approval(c)); err != nil {
						t.Fatalf("after %s: apply again: %v", step, err)
					}
				}
				w.assertInstalled(c, lock, "at the end of "+step)
			}
			// A failed apply reverts itself; only a dead process leaves a record.
			if interrupt && recovered == 0 {
				t.Fatal("no step left a record to recover")
			}
		})
	}
}

func TestUndoOfAWebSkillBrokenAtEveryStep(t *testing.T) {
	for _, interrupt := range []bool{false, true} {
		t.Run(map[bool]string{false: "failure", true: "interruption"}[interrupt], func(t *testing.T) {
			recovered, finished := 0, false
			for at := 1; !finished; at++ {
				w, c := stagedTaste(t, "")
				before := w.agentsTree()
				if _, err := w.svc.Apply(t.Context(), approval(c)); err != nil {
					t.Fatalf("Apply: %v", err)
				}
				after := w.agentsTree()
				w.trip.arm(at, interrupt)

				killed := interrupted(func() {
					_, _ = w.svc.Undo(context.Background(), updates.UndoRequest{Target: tasteTarget})
				})

				reached := w.trip.count() >= at
				step := "end"
				if reached {
					step = w.trip.ops[at-1]
				}
				finished = !reached
				w.reopen()
				if _, ok := w.operation(); ok {
					if _, err := w.svc.Recover(t.Context()); err != nil {
						t.Fatalf("Recover after %d (%s): %v", at, step, err)
					}
					recovered++
					w.assertAgentsTree(before, "recover of an undo after "+step)
					continue
				}
				// With no record, the store is one version or the other, whole.
				if got := w.agentsTree(); !maps.Equal(got, before) && !maps.Equal(got, after) {
					t.Fatalf("no record after %s (killed %v) and neither version installed", step, killed)
				}
			}
			// A failed undo reverts itself; only a dead process leaves a record.
			if interrupt && recovered == 0 {
				t.Fatal("no step left a record to recover")
			}
		})
	}
}

// The double used elsewhere keeps a web update as the real store does.
func TestFakeLockStoreKeepsAWebUpdate(t *testing.T) {
	entry := domain.LockEntry{
		Name: "ui-taste", SourceType: "well-known", SourceURL: tasteOldURL, SourceBaseURL: siteURL,
		WellKnownDigest: digestOf(tasteV1), InstalledAt: "2026-01-01T00:00:00.000Z",
	}
	store := fakes.NewSkillsLockStore(entry)
	read := func() domain.LockEntry {
		lock, err := store.Read()
		if err != nil {
			t.Fatal(err)
		}
		return lock.Entries[0]
	}
	original := read()

	err := store.UpdateEntry("ui-taste", ports.LockEntryUpdate{
		WebDigest: digestOf(tasteV2), SourceURL: baseURL + "ui-taste/SKILL.md", UpdatedAt: time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("UpdateEntry: %v", err)
	}
	got := read()
	if got.WellKnownDigest != digestOf(tasteV2) || got.SourceURL != baseURL+"ui-taste/SKILL.md" ||
		got.SkillFolderHash != "" || got.SourceBaseURL != siteURL || got.InstalledAt != entry.InstalledAt {
		t.Errorf("updated = %+v", got)
	}

	if err := store.RestoreEntry("ui-taste", original.Raw); err != nil {
		t.Fatalf("RestoreEntry: %v", err)
	}
	if got := read(); got.WellKnownDigest != entry.WellKnownDigest || got.SourceBaseURL != siteURL ||
		string(got.Raw) != string(original.Raw) {
		t.Errorf("restored = %+v", got)
	}
}
