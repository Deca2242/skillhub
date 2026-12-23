package app_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/background"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
	"github.com/Deca2242/skillhub/internal/updates"
)

const (
	tasteID    = "lock:ui-taste"
	siteMDNext = "---\nname: ui-taste\ndescription: Taste for UI.\n---\n\nUse better taste.\n"
)

// webMachine is a machine with ui-taste installed from uizze.sh, the only
// entry of its lock, and an app whose notifications the test can read.
type webMachine struct {
	*machine
	web      *fakes.Web
	notifier *fakes.Notifier
}

func newWebMachine(t *testing.T) *webMachine {
	t.Helper()
	w := &webMachine{machine: newMachine(t), web: uizze(), notifier: fakes.NewNotifier()}
	w.writeLock(nil)
	w.rebuild(w.web, nil)
	rev, err := w.app.ResolveInstall(bg, "https://uizze.sh@ui-taste")
	must(t, err)
	p, err := w.app.PlanInstall(bg, rev, []string{"claude-code"})
	must(t, err)
	w.apply(p)
	return w
}

// rebuild composes the app again, as a new process does; wrap, when not nil,
// wraps the lock.
func (w *webMachine) rebuild(web ports.HTTPSFetcher, wrap func(ports.SkillsLockStore) ports.SkillsLockStore) {
	w.t.Helper()
	files := fsadapter.NewFileOps(w.p.Guard())
	agents, err := data.LoadAgents(w.p, files)
	must(w.t, err)
	lock := skillslock.New(w.p, files)
	var store ports.SkillsLockStore = lock
	if wrap != nil {
		store = wrap(lock)
	}
	w.app, err = app.New(app.Deps{
		Paths: w.p, Agents: agents, Files: files, Dirs: fsadapter.NewScanner(w.p.Guard()),
		Lock: store, ManagedLock: lock, Links: fsadapter.NewLinkOps(w.p.Guard()),
		State: w.state, Settings: w.settings, GitHub: w.gh, Git: w.git,
		Notifier: w.notifier, Background: fakes.NewBackgroundService(), Clock: w.clock,
		ProcDir: w.proc, Web: web,
	})
	must(w.t, err)
}

func (w *webMachine) publish(md string) { w.web.Serve(siteSkill+"/SKILL.md", []byte(md)) }

func (w *webMachine) check() app.CheckResult {
	w.t.Helper()
	res, err := w.app.Check(bg, app.CheckOptions{})
	must(w.t, err)
	return res
}

// candidate publishes the next version, checks and returns its candidate.
func (w *webMachine) candidate() domain.UpdateCandidate {
	w.t.Helper()
	w.publish(siteMDNext)
	w.check()
	c, err := w.app.CandidateFor(tasteID)
	must(w.t, err)
	return c
}

func (w *webMachine) read(rel string) string {
	w.t.Helper()
	b, err := os.ReadFile(w.h.Path(rel))
	must(w.t, err)
	return string(b)
}

func (w *webMachine) entry() domain.LockEntry {
	w.t.Helper()
	lock, err := skillslock.New(w.p, fsadapter.NewFileOps(w.p.Guard())).Read()
	must(w.t, err)
	i := slices.IndexFunc(lock.Entries, func(e domain.LockEntry) bool { return e.Name == "ui-taste" })
	if i < 0 {
		w.t.Fatal("ui-taste left the lock")
	}
	return lock.Entries[i]
}

func (w *webMachine) unchecked() (app.UncheckedSkill, bool) {
	w.t.Helper()
	got, err := w.app.UncheckedSkills(bg)
	must(w.t, err)
	i := slices.IndexFunc(got, func(u app.UncheckedSkill) bool { return u.ID == tasteID })
	if i < 0 {
		return app.UncheckedSkill{}, false
	}
	return got[i], true
}

func (w *webMachine) skillState() domain.Skill {
	w.t.Helper()
	skills, err := w.app.Skills(bg)
	must(w.t, err)
	i := slices.IndexFunc(skills, func(s domain.Skill) bool { return s.ID == tasteID })
	if i < 0 {
		w.t.Fatal("ui-taste left the inventory")
	}
	return skills[i]
}

const storedMD = ".agents/skills/ui-taste/SKILL.md"

func approvalOf(c domain.UpdateCandidate) updates.Approval {
	return updates.Approval{CandidateID: c.ID, ToSHA: c.ToSHA}
}

// The whole path of a website skill through the facade: checked, announced by
// the background check, reviewed, approved and undone byte for byte.
func TestAWebSkillIsCheckedReviewedAppliedAndUndone(t *testing.T) {
	w := newWebMachine(t)
	w.publish(siteMDNext)
	var announced []string
	res, err := w.app.Check(bg, app.CheckOptions{Notify: true, Message: func(d background.Decision) (string, string) {
		for _, c := range d.NewCandidates {
			announced = append(announced, c.Target)
		}
		return "title", "body"
	}})
	must(t, err)
	if !res.Notified || len(w.notifier.Sent()) != 1 || !slices.Contains(announced, tasteID) {
		t.Fatalf("background check = %+v, announced %q", res, announced)
	}
	c, err := w.app.CandidateFor(tasteID)
	must(t, err)
	if _, ok := w.unchecked(); ok {
		t.Error("a website skill that is checked is listed as unchecked")
	}
	if got := w.skillState().State; got != domain.StateUpdateAvailable {
		t.Errorf("state = %s", got)
	}

	before, lockBefore := homeLines(t, w.machine), w.entry()
	review, err := w.app.DiffForReview(bg, c)
	must(t, err)
	if review.LocallyModified || review.Split() || len(review.Installed) != 1 ||
		!strings.Contains(review.Installed[0].Unified, "+Use better taste.") {
		t.Errorf("review = %+v", review)
	}
	caps, err := w.app.CapabilitiesForReview(bg, c.ID)
	must(t, err)
	if caps.LocallyModified || len(caps.Skills) != 1 || caps.Skills[0].ID != tasteID {
		t.Errorf("capabilities = %+v", caps)
	}

	got, err := w.app.Apply(bg, approvalOf(c))
	if err != nil || got.Outcome != updates.OutcomeApplied {
		t.Fatalf("Apply = %+v, %v", got, err)
	}
	if md := w.read(storedMD); md != siteMDNext {
		t.Errorf("installed = %q", md)
	}
	if e := w.entry(); e.WellKnownDigest != c.Web.ToDigest || e.SkillFolderHash != "" || e.WellKnownDigest == lockBefore.WellKnownDigest {
		t.Errorf("lock entry = %+v", e)
	}
	if got := w.skillState().State; got != domain.StateUpToDate {
		t.Errorf("state after apply = %s", got)
	}

	if _, err := w.app.Undo(bg, updates.UndoRequest{Target: tasteID}); err != nil {
		t.Fatalf("Undo = %v", err)
	}
	if d := homeDiff(before, homeLines(t, w.machine)); d != "" {
		t.Errorf("undo left:\n%s", d)
	}
}

func TestAWebUpdateCanBeSkipped(t *testing.T) {
	w := newWebMachine(t)
	c := w.candidate()
	before := homeLines(t, w.machine)

	must(t, w.app.Skip(bg, approvalOf(c)))
	w.check()

	if _, err := w.app.CandidateFor(tasteID); !errors.Is(err, app.ErrNoCandidate) {
		t.Errorf("CandidateFor after skip = %v, want ErrNoCandidate", err)
	}
	if d := homeDiff(before, homeLines(t, w.machine)); d != "" {
		t.Errorf("skip changed the home:\n%s", d)
	}
}

// dyingLock dies right after writing an entry, between the two halves of an
// apply.
type dyingLock struct{ ports.SkillsLockStore }

func (d dyingLock) UpdateEntry(name string, u ports.LockEntryUpdate) error {
	if err := d.SkillsLockStore.UpdateEntry(name, u); err != nil {
		return err
	}
	panic("process died")
}

func TestAnInterruptedWebApplyIsRecovered(t *testing.T) {
	w := newWebMachine(t)
	c := w.candidate()
	before := homeLines(t, w.machine)
	w.rebuild(w.web, func(s ports.SkillsLockStore) ports.SkillsLockStore { return dyingLock{s} })
	func() {
		defer func() { _ = recover() }()
		_, _ = w.app.Apply(context.Background(), approvalOf(c))
		t.Error("the apply was not interrupted")
	}()
	w.rebuild(w.web, nil)

	if op, ok, err := w.app.Interrupted(); err != nil || !ok || op.Target != tasteID {
		t.Fatalf("Interrupted = %+v, %v, %v", op, ok, err)
	}
	if s := w.skillState(); !slices.Contains(s.Issues, domain.IssueInterruptedUpdate) {
		t.Errorf("issues = %v", s.Issues)
	}
	if _, err := w.app.Recover(bg); err != nil {
		t.Fatalf("Recover = %v", err)
	}
	if d := homeDiff(before, homeLines(t, w.machine)); d != "" {
		t.Errorf("recover left:\n%s", d)
	}
}

// A website publishes no earlier version: the review of an edited folder is
// the installed → staged diff, and GitHub is never asked for a digest, even
// when the lock entry has meanwhile become a GitHub one.
func TestDiffForReviewOfAnEditedWebSkillNeverAsksGitHub(t *testing.T) {
	w := newWebMachine(t)
	must(t, os.WriteFile(filepath.Join(w.p.StoreDir(), "ui-taste", "SKILL.md"), []byte(siteMD+"mine\n"), 0o644))
	c := w.candidate()
	want, err := w.app.Diff(bg, c)
	must(t, err)
	caps, err := w.app.CapabilitiesForReview(bg, c.ID)
	must(t, err)
	if !caps.LocallyModified {
		t.Error("capabilities do not report the local edit")
	}

	for _, lock := range []string{"web", "github"} {
		if lock == "github" {
			w.writeLock([]domain.LockEntry{{Name: "ui-taste", SourceType: "github", Source: "acme/skills"}})
		}
		calls := len(w.gh.Calls())
		got, err := w.app.DiffForReview(bg, c)
		if err != nil {
			t.Fatalf("%s lock: DiffForReview = %v", lock, err)
		}
		if !got.LocallyModified || got.RegisteredAvailable || got.Split() || !slices.Equal(got.Installed, want) ||
			got.User != nil || got.Author != nil {
			t.Errorf("%s lock: review = %+v", lock, got)
		}
		if asked := w.gh.Calls()[calls:]; len(asked) != 0 {
			t.Errorf("%s lock: GitHub was asked: %+v", lock, asked)
		}
	}
}

func TestAWebSkillWhoseCheckFailedIsListed(t *testing.T) {
	w := newWebMachine(t)
	w.web.Fail(siteIndex, errors.New("offline"))
	w.web.Fail("https://uizze.sh/.well-known/skills/index.json", errors.New("offline"))
	w.check()

	got, ok := w.unchecked()
	if !ok || got.Reason != app.UncheckedCheckFailed || got.CheckedAt.IsZero() {
		t.Errorf("unchecked = %+v, %v", got, ok)
	}
}

// Without a web client nothing is consulted and nothing fails.
func TestAnAppWithoutAWebClientLeavesWebSkillsUnchecked(t *testing.T) {
	w := newWebMachine(t)
	w.publish(siteMDNext)
	w.rebuild(nil, nil)
	asked := len(w.web.URLs())

	res := w.check()

	i := slices.IndexFunc(res.Report.Targets, func(tc updates.TargetCheck) bool { return tc.Target == tasteID })
	if i < 0 || res.Report.Targets[i].Outcome != updates.CheckNotChecked || !res.Report.Targets[i].WebSource {
		t.Errorf("targets = %+v", res.Report.Targets)
	}
	if got, ok := w.unchecked(); !ok || got.Reason != app.UncheckedWebSource {
		t.Errorf("unchecked = %+v, %v", got, ok)
	}
	if len(w.web.URLs()) != asked {
		t.Error("the website was consulted")
	}
}
