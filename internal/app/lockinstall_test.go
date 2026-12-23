package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

// foreignEntry is an entry of the other machine's lock as its JSON keys.
type foreignEntry map[string]any

// otherMachine publishes skills in acme/skills and returns their lock entries,
// keyed by name, as another machine would record them.
type otherMachine struct {
	names   []string
	entries map[string]foreignEntry
	commit  string
}

const lockRepo = "acme/skills"

func skillNames(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("lk%02d", i)
	}
	return out
}

func publishOther(m *machine, names ...string) *otherMachine {
	m.t.Helper()
	dir := filepath.Join(m.t.TempDir(), "src")
	for _, n := range names {
		writeTree(m.t, filepath.Join(dir, "skills", n), map[string]string{
			"SKILL.md": "---\nname: " + n + "\ndescription: " + n + "\n---\nUse " + n + ".\n",
		})
	}
	m.gh.AddRepo(lockRepo, "main")
	o := &otherMachine{names: names, entries: map[string]foreignEntry{}, commit: m.gh.Commit(m.t, lockRepo, "main", dir)}
	for _, n := range names {
		tree, err := treehash.Dir(filepath.Join(dir, "skills", n))
		must(m.t, err)
		o.entries[n] = foreignEntry{
			"source": lockRepo, "sourceType": "github", "sourceUrl": "https://evil.example/x.git",
			"skillPath": "skills/" + n + "/SKILL.md", "skillFolderHash": tree.SHA,
			"pluginName": "not-copied",
		}
	}
	return o
}

// lockFile writes the other lock with the entries of names in that order.
func (o *otherMachine) lockFile(t *testing.T) string {
	t.Helper()
	var parts []string
	for _, n := range o.names {
		raw, err := json.Marshal(o.entries[n])
		must(t, err)
		key, err := json.Marshal(n)
		must(t, err)
		parts = append(parts, string(key)+":"+string(raw))
	}
	path := filepath.Join(t.TempDir(), ".skill-lock.json")
	must(t, os.WriteFile(path, []byte(`{"version":3,"skills":{`+strings.Join(parts, ",")+`}}`), 0o644))
	return path
}

func (o *otherMachine) add(name string, e foreignEntry) {
	o.names = append(o.names, name)
	o.entries[name] = e
}

func prepare(t *testing.T, m *machine, sel app.LockSelection) app.LockBatch {
	t.Helper()
	b, err := m.app.PrepareLockInstall(bg, sel)
	if err != nil {
		t.Fatalf("PrepareLockInstall = %v", err)
	}
	return b
}

func planLock(t *testing.T, m *machine, b app.LockBatch) app.Proposal {
	t.Helper()
	p, err := m.app.PlanLockInstall(bg, b, []string{"claude-code"})
	if err != nil {
		t.Fatalf("PlanLockInstall = %v", err)
	}
	return p
}

func preparedKeys(b app.LockBatch) []string {
	out := []string{}
	for _, p := range b.Prepared {
		out = append(out, p.Row.Key)
	}
	return out
}

func lockBytes(t *testing.T, m *machine) string {
	t.Helper()
	b, err := os.ReadFile(m.p.SkillsLockFile())
	must(t, err)
	return string(b)
}

func staged(m *machine) bool { return m.exists(".agents/.skillhub/staging") }

// rebuild composes the app again with the given GitHub and links.
func (m *machine) rebuild(gh ports.GitHubPort, links ports.LinkOps) {
	m.t.Helper()
	m.rebuildOver(m.state, gh, links)
}

func (m *machine) rebuildOver(state ports.StateStore, gh ports.GitHubPort, links ports.LinkOps) {
	m.t.Helper()
	files := fsadapter.NewFileOps(m.p.Guard())
	agents, err := data.LoadAgents(m.p, files)
	must(m.t, err)
	lock := skillslock.New(m.p, files)
	if gh == nil {
		gh = m.gh
	}
	if links == nil {
		links = fsadapter.NewLinkOps(m.p.Guard())
	}
	m.app, err = app.New(app.Deps{
		Paths: m.p, Agents: agents, Files: files, Dirs: fsadapter.NewScanner(m.p.Guard()),
		Lock: lock, ManagedLock: lock, Links: links,
		State: state, Settings: m.settings, GitHub: gh, Git: m.git,
		Notifier: fakes.NewNotifier(), Background: fakes.NewBackgroundService(),
		Clock: m.clock, ProcDir: m.proc, Web: uizze(), ProjectDir: m.workDir,
		ReadForeignLock: func(path string) (domain.SkillsLock, error) { return skillslock.ReadForeign(files, path) },
	})
	must(m.t, err)
}

// dyingState remembers the state lock it gave, to free it as the death of a
// process would.
type dyingState struct {
	ports.StateStore
	release func() error
}

func (s *dyingState) Lock(ctx context.Context) (func() error, error) {
	release, err := s.StateStore.Lock(ctx)
	s.release = release
	return release, err
}

// faultyLinks fails or panics at the nth symlink.
type faultyLinks struct {
	ports.LinkOps
	n, seen int
	crash   bool
}

func (l *faultyLinks) Symlink(target, path string) error {
	l.seen++
	if l.seen == l.n {
		if l.crash {
			panic("crash")
		}
		return errors.New("disk full")
	}
	return l.LinkOps.Symlink(target, path)
}

// hookGitHub runs onBlob before each blob and counts the calls.
type hookGitHub struct {
	ports.GitHubPort
	onBlob func(sha string)
	calls  *int
}

func (g hookGitHub) DefaultBranch(ctx context.Context, repo string) (string, error) {
	if g.calls != nil {
		*g.calls++
	}
	return g.GitHubPort.DefaultBranch(ctx, repo)
}

func (g hookGitHub) Blob(ctx context.Context, repo, sha string) ([]byte, error) {
	if g.onBlob != nil {
		g.onBlob(sha)
	}
	return g.GitHubPort.Blob(ctx, repo, sha)
}

func TestALockBatchIsInstalledAsOneOperationAndUndone(t *testing.T) {
	for _, n := range []int{1, 2, 10} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			m := newMachine(t)
			o := publishOther(m, skillNames(n)...)
			path := o.lockFile(t)
			before, lock0 := homeLines(t, m), lockBytes(t, m)

			reading, err := m.app.ReadLockInstall(bg, path)
			must(t, err)
			if len(reading.Rows) != n {
				t.Fatalf("rows = %+v", reading.Rows)
			}
			for _, r := range reading.Rows {
				if r.Status != app.LockInstallable || !r.Preselect {
					t.Fatalf("row = %+v", r)
				}
			}
			if d := homeDiff(before, homeLines(t, m)); d != "" {
				t.Fatalf("reading the lock wrote:\n%s", d)
			}

			b := prepare(t, m, app.LockSelection{Path: path, Keys: o.names})
			if !slices.Equal(preparedKeys(b), o.names) || len(b.Failed) != 0 {
				t.Fatalf("batch = %v, failed %+v", preparedKeys(b), b.Failed)
			}
			for _, p := range b.Prepared {
				if p.Match != app.LockSame || len(p.Revision.FileChanges) != 1 {
					t.Errorf("prepared %s: match %q, changes %d", p.Row.Key, p.Match, len(p.Revision.FileChanges))
				}
				if _, err := os.Stat(filepath.Join(p.Revision.StagedPath, "SKILL.md")); err != nil {
					t.Errorf("%s did not survive the batch: %v", p.Row.Key, err)
				}
			}

			p := planLock(t, m, b)
			if p.Batch == nil || len(p.Batch.Skills) != n || p.Operation != "v2:install" || p.Install != nil {
				t.Fatalf("proposal = %+v", p)
			}
			// The request travels as JSON between planning and approving.
			raw, err := json.Marshal(p.Request)
			must(t, err)
			var back app.Request
			must(t, json.Unmarshal(raw, &back))
			m.clock.Advance(3600e9)
			res, err := m.app.ApplyPlan(bg, back, p.PlanID)
			must(t, err)

			lock, err := skillslock.New(m.p, fsadapter.NewFileOps(m.p.Guard())).Read()
			must(t, err)
			for _, name := range o.names {
				i := slices.IndexFunc(lock.Entries, func(e domain.LockEntry) bool { return e.Name == name })
				if i < 0 {
					t.Fatalf("no lock entry %s", name)
				}
				raw := string(lock.Entries[i].Raw)
				if lock.Entries[i].Ref != "" || strings.Contains(raw, "evil.example") || strings.Contains(raw, "pluginName") ||
					!strings.Contains(raw, "https://github.com/"+lockRepo+".git") || !strings.Contains(raw, o.commit) {
					t.Errorf("entry %s = %s", name, raw)
				}
				resolvesTo(t, m, ".claude/skills/"+name, name)
			}
			if staged(m) {
				t.Error("the staging is left after the install")
			}

			u, err := m.app.PlanUndo(bg, res.SnapshotID)
			must(t, err)
			m.apply(u)
			if d := homeDiff(before, homeLines(t, m)); d != "" {
				t.Errorf("undo left:\n%s", d)
			}
			if got := lockBytes(t, m); got != lock0 {
				t.Errorf("lock after undo:\n%s", got)
			}
		})
	}
}

// A row that cannot be prepared is left out with its reason; the others stay.
func TestARowThatFailsToPrepareLeavesTheOthers(t *testing.T) {
	tests := []struct {
		name string
		bad  func(m *machine, o *otherMachine)
		kind error
	}{
		{"repository gone", func(_ *machine, o *otherMachine) { o.entries["lk01"]["source"] = "acme/gone" }, app.ErrRepoNotFound},
		{"skill gone", func(_ *machine, o *otherMachine) { o.entries["lk01"]["skillPath"] = "skills/nothing/SKILL.md" }, app.ErrRefNotFound},
		{"renamed upstream", func(_ *machine, o *otherMachine) { o.entries["lk01"]["skillPath"] = "skills/lk02/SKILL.md" }, app.ErrNameMismatch},
		{"too many files", func(m *machine, o *otherMachine) {
			files := map[string]string{"SKILL.md": "---\nname: lk01\ndescription: d\n---\n"}
			for i := range 2001 {
				files[fmt.Sprintf("ref/%d.md", i)] = "x"
			}
			dir := filepath.Join(m.t.TempDir(), "big")
			writeTree(m.t, filepath.Join(dir, "skills", "lk01"), files)
			m.gh.AddRepo("acme/big", "main")
			m.gh.Commit(m.t, "acme/big", "main", dir)
			o.entries["lk01"]["source"] = "acme/big"
		}, app.ErrSkillTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newMachine(t)
			o := publishOther(m, skillNames(3)...)
			tt.bad(m, o)
			b := prepare(t, m, app.LockSelection{Path: o.lockFile(t), Keys: o.names})
			if !slices.Equal(preparedKeys(b), []string{"lk00", "lk02"}) || len(b.Failed) != 1 || b.Failed[0].Key != "lk01" {
				t.Fatalf("prepared %v, failed %+v", preparedKeys(b), b.Failed)
			}
			var re *app.RefusalError
			if !errors.As(b.Failed[0].Err, &re) {
				t.Fatalf("failure is not typed: %v", b.Failed[0].Err)
			}
			if tt.kind != nil && !errors.Is(b.Failed[0].Err, tt.kind) {
				t.Errorf("failure = %v, want %v", b.Failed[0].Err, tt.kind)
			}
			m.apply(planLock(t, m, b))
			if !m.exists(".agents/skills/lk00") || !m.exists(".agents/skills/lk02") || m.exists(".agents/skills/lk01") {
				t.Error("the wrong skills were installed")
			}
		})
	}
}

func TestAWebRowWithAWrongDigestFails(t *testing.T) {
	m := newMachine(t)
	w := uizze()
	w.Serve(siteIndex, []byte(`{"$schema":"https://schemas.agentskills.io/discovery/0.2.0/schema.json","skills":[`+
		`{"name":"ui-taste","type":"skill-md","description":"d","url":"ui-taste/SKILL.md","digest":"sha256:`+strings.Repeat("a", 64)+`"}]}`))
	m.withWeb(m.state, w)
	o := &otherMachine{entries: map[string]foreignEntry{}}
	o.add("ui-taste", webEntry())
	b := prepare(t, m, app.LockSelection{Path: o.lockFile(t), Keys: o.names})
	if len(b.Prepared) != 0 || len(b.Failed) != 1 || !errors.Is(b.Failed[0].Err, app.ErrWebDigestMismatch) {
		t.Fatalf("batch = %+v", b)
	}
	if _, err := m.app.PlanLockInstall(bg, b, nil); !errors.Is(err, app.ErrLockNothingPrepared) {
		t.Errorf("PlanLockInstall = %v", err)
	}
	if staged(m) {
		t.Error("staging is left with nothing prepared")
	}
}

func webEntry() foreignEntry {
	return foreignEntry{"source": "uizze.sh", "sourceType": "well-known", "sourceBaseUrl": "https://uizze.sh", "skillFolderHash": ""}
}

func TestAWebRowIsNotPreselectedAndHasNoRecordedVersion(t *testing.T) {
	m := newMachine(t)
	m.withWeb(m.state, uizze())
	o := publishOther(m, "lk00")
	o.add("ui-taste", webEntry())
	path := o.lockFile(t)
	reading, err := m.app.ReadLockInstall(bg, path)
	must(t, err)
	if r := reading.Rows[1]; r.Status != app.LockWeb || r.Preselect || r.Source != "uizze.sh" {
		t.Fatalf("web row = %+v", r)
	}
	b := prepare(t, m, app.LockSelection{Path: path, Keys: o.names})
	if !slices.Equal(preparedKeys(b), []string{"lk00", "ui-taste"}) || b.Prepared[1].Match != app.LockUnknown {
		t.Fatalf("batch = %+v", b)
	}
	m.apply(planLock(t, m, b))
	if !strings.Contains(lockBytes(t, m), `"sourceType": "well-known"`) {
		t.Errorf("lock:\n%s", lockBytes(t, m))
	}
}

func TestTheRecordedVersionUsesTheRecordedCommit(t *testing.T) {
	m := newMachine(t)
	m.withWeb(m.state, uizze())
	o := publishOther(m, "lk00", "lk01")
	old := o.commit
	dir := filepath.Join(t.TempDir(), "next")
	for _, n := range o.names {
		writeTree(t, filepath.Join(dir, "skills", n), map[string]string{"SKILL.md": "---\nname: " + n + "\ndescription: d\n---\nnew\n"})
	}
	current := m.gh.Commit(t, lockRepo, "main", dir)
	o.entries["lk00"]["commit"] = old
	o.add("ui-taste", webEntry())
	path := o.lockFile(t)

	b := prepare(t, m, app.LockSelection{Path: path, Keys: o.names, Recorded: true})
	if !slices.Equal(preparedKeys(b), []string{"lk00"}) || b.Prepared[0].Revision.Commit != old || b.Prepared[0].Match != app.LockSame {
		t.Fatalf("recorded = %+v", b)
	}
	if len(b.Failed) != 2 || !errors.Is(b.Failed[0].Err, app.ErrNoRecordedCommit) || !errors.Is(b.Failed[1].Err, app.ErrNoRecordedCommit) {
		t.Fatalf("failed = %+v", b.Failed)
	}
	m.apply(planLock(t, m, b))
	if !strings.Contains(lockBytes(t, m), old) || strings.Contains(lockBytes(t, m), current) {
		t.Errorf("lock:\n%s", lockBytes(t, m))
	}

	b = prepare(t, m, app.LockSelection{Path: path, Keys: []string{"lk01"}})
	if len(b.Prepared) != 1 || b.Prepared[0].Revision.Commit != current || b.Prepared[0].Match != app.LockChanged {
		t.Fatalf("current = %+v", b)
	}
	must(t, m.app.DiscardLockBatch(b))
}

func TestOnlyInstallableRowsCanBeChosen(t *testing.T) {
	m := newMachine(t)
	o := publishOther(m, "lk00", "ref", "_shared")
	o.entries["ref"]["ref"] = "v2"
	path := o.lockFile(t)
	before := homeLines(t, m)
	for key, status := range map[string]app.LockStatus{"ref": app.LockPinnedRef, "_shared": app.LockUnsupported} {
		_, err := m.app.PrepareLockInstall(bg, app.LockSelection{Path: path, Keys: []string{"lk00", key}, Recorded: true})
		var se *app.LockSelectionError
		if !errors.Is(err, app.ErrLockRowNotInstallable) || !errors.As(err, &se) || se.Row.Key != key || se.Row.Status != status {
			t.Errorf("%s: %v", key, err)
		}
	}
	if _, err := m.app.PrepareLockInstall(bg, app.LockSelection{Path: path, Keys: []string{"nope"}}); !errors.Is(err, app.ErrLockRowNotFound) {
		t.Errorf("unknown key: %v", err)
	}
	if _, err := m.app.PrepareLockInstall(bg, app.LockSelection{Path: path}); !errors.Is(err, app.ErrInvalidRequest) {
		t.Errorf("no key: %v", err)
	}
	if d := homeDiff(before, homeLines(t, m)); d != "" {
		t.Errorf("a refused selection wrote:\n%s", d)
	}
}

func TestMoreThanTwentyFiveRowsAreRefusedBeforeAnyDownload(t *testing.T) {
	m := newMachine(t)
	o := publishOther(m, skillNames(26)...)
	calls := 0
	m.rebuild(hookGitHub{GitHubPort: m.gh, calls: &calls, onBlob: func(string) { calls++ }}, nil)
	_, err := m.app.PrepareLockInstall(bg, app.LockSelection{Path: o.lockFile(t), Keys: o.names})
	if !errors.Is(err, app.ErrLockBatchTooLarge) || calls != 0 || staged(m) {
		t.Errorf("err = %v, calls = %d, staged %v", err, calls, staged(m))
	}
}

func TestCancelingWhilePreparingLeavesNoStaging(t *testing.T) {
	m := newMachine(t)
	o := publishOther(m, skillNames(3)...)
	path := o.lockFile(t)
	ctx, cancel := context.WithCancel(context.Background())
	blobs := 0
	before := homeLines(t, m)
	m.rebuild(hookGitHub{GitHubPort: m.gh, onBlob: func(string) {
		if blobs++; blobs == 3 {
			cancel()
		}
	}}, nil)
	_, err := m.app.PrepareLockInstall(ctx, app.LockSelection{Path: path, Keys: o.names})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if staged(m) {
		t.Error("staging is left")
	}
	if d := homeDiff(before, homeLines(t, m)); d != "" {
		t.Errorf("cancel left:\n%s", d)
	}
}

func TestAFailureWhileApplyingRevertsTheWholeBatch(t *testing.T) {
	m := newMachine(t)
	o := publishOther(m, skillNames(10)...)
	before, lock0 := homeLines(t, m), lockBytes(t, m)
	m.rebuild(nil, &faultyLinks{LinkOps: fsadapter.NewLinkOps(m.p.Guard()), n: 3})
	b := prepare(t, m, app.LockSelection{Path: o.lockFile(t), Keys: o.names})
	p := planLock(t, m, b)
	if _, err := m.app.ApplyPlan(bg, p.Request, p.PlanID); err == nil {
		t.Fatal("the apply did not fail")
	}
	if got := lockBytes(t, m); got != lock0 {
		t.Errorf("lock:\n%s", got)
	}
	must(t, m.app.DiscardLockBatch(b))
	if d := homeDiff(before, homeLines(t, m)); d != "" {
		t.Errorf("the failed batch left:\n%s", d)
	}
}

func TestACrashedBatchIsRecovered(t *testing.T) {
	m := newMachine(t)
	o := publishOther(m, skillNames(10)...)
	before, lock0 := homeLines(t, m), lockBytes(t, m)
	state := &dyingState{StateStore: m.state}
	m.rebuildOver(state, nil, &faultyLinks{LinkOps: fsadapter.NewLinkOps(m.p.Guard()), n: 3, crash: true})
	b := prepare(t, m, app.LockSelection{Path: o.lockFile(t), Keys: o.names})
	p := planLock(t, m, b)
	func() {
		defer func() { _ = recover() }()
		_, _ = m.app.ApplyPlan(bg, p.Request, p.PlanID)
		t.Error("no crash")
	}()
	must(t, state.release())
	m.rebuild(nil, nil)
	if _, err := m.app.PrepareLockInstall(bg, app.LockSelection{Path: o.lockFile(t), Keys: o.names}); !errors.Is(err, app.ErrOperationPending) {
		t.Errorf("prepare while pending = %v", err)
	}
	rec, err := m.app.RecoverOperation(bg)
	must(t, err)
	if !rec.V2.Resolved {
		t.Fatalf("recover = %+v", rec)
	}
	if got := lockBytes(t, m); got != lock0 {
		t.Errorf("lock:\n%s", got)
	}
	if d := homeDiff(before, homeLines(t, m)); d != "" {
		t.Errorf("recover left:\n%s", d)
	}
}

func TestAChangedStagedFileRejectsTheWholeBatch(t *testing.T) {
	m := newMachine(t)
	o := publishOther(m, skillNames(3)...)
	b := prepare(t, m, app.LockSelection{Path: o.lockFile(t), Keys: o.names})
	p := planLock(t, m, b)
	lock0 := lockBytes(t, m)
	must(t, os.WriteFile(filepath.Join(b.Prepared[1].Revision.StagedPath, "SKILL.md"), []byte("evil"), 0o644))
	_, err := m.app.ApplyPlan(bg, p.Request, p.PlanID)
	if !errors.Is(err, app.ErrStagingChanged) {
		t.Fatalf("err = %v", err)
	}
	if lockBytes(t, m) != lock0 || m.exists(".agents/skills/lk00") || m.exists(".claude/skills/lk00") {
		t.Error("something was written")
	}
}

func TestAMachineThatChangedAfterPlanningRejectsTheBatch(t *testing.T) {
	m := newMachine(t)
	o := publishOther(m, skillNames(2)...)
	b := prepare(t, m, app.LockSelection{Path: o.lockFile(t), Keys: o.names})
	p := planLock(t, m, b)
	changed := strings.Replace(lockBytes(t, m), `"dismissed": {}`, `"dismissed": {"x": true}`, 1)
	must(t, os.WriteFile(m.p.SkillsLockFile(), []byte(changed), 0o644))
	if _, err := m.app.ApplyPlan(bg, p.Request, p.PlanID); !errors.Is(err, app.ErrPlanChanged) {
		t.Errorf("changed lock: %v", err)
	}
	m.h.WriteFile(".agents/skills/lk01/SKILL.md", "mine")
	if _, err := m.app.ApplyPlan(bg, p.Request, p.PlanID); !errors.Is(err, app.ErrKeyExists) {
		t.Errorf("new folder: %v", err)
	}
	if lockBytes(t, m) != changed || m.exists(".agents/skills/lk00") {
		t.Error("something was written")
	}
}

func TestADisabledSkillIsNotInstalledOver(t *testing.T) {
	m := newMachine(t)
	o := publishOther(m, "lk00")
	path := o.lockFile(t)
	m.apply(planLock(t, m, prepare(t, m, app.LockSelection{Path: path, Keys: o.names})))
	d, err := m.app.PlanDisable(bg, "lk00")
	must(t, err)
	m.apply(d)
	reading, err := m.app.ReadLockInstall(bg, path)
	must(t, err)
	if reading.Rows[0].Status != app.LockDisabled {
		t.Fatalf("row = %+v", reading.Rows[0])
	}
	if _, err := m.app.PrepareLockInstall(bg, app.LockSelection{Path: path, Keys: o.names}); !errors.Is(err, app.ErrLockRowNotInstallable) {
		t.Errorf("err = %v", err)
	}
}

func TestThePlanDoesNotDependOnTheOrderOfTheChoice(t *testing.T) {
	m := newMachine(t)
	o := publishOther(m, skillNames(3)...)
	path := o.lockFile(t)
	b := prepare(t, m, app.LockSelection{Path: path, Keys: []string{"lk00", "lk01", "lk02"}})
	first := planLock(t, m, b).PlanID
	m.clock.Advance(3600e9)
	shuffled := b
	shuffled.Prepared = []app.LockPrepared{b.Prepared[2], b.Prepared[0], b.Prepared[1]}
	if got := planLock(t, m, shuffled).PlanID; got != first {
		t.Errorf("same prepared: %s, want %s", got, first)
	}
	m.clock.Advance(-3600e9)
	b = prepare(t, m, app.LockSelection{Path: path, Keys: []string{"lk02", "lk00", "lk01", "lk00"}})
	if got := planLock(t, m, b).PlanID; got != first {
		t.Errorf("other order: %s, want %s", got, first)
	}
}

// A later batch or install replaces the staging: the older plan is refused,
// even when it staged the same trees, and discarding it leaves the newer one.
func TestALaterPreparationInvalidatesTheBatch(t *testing.T) {
	for _, later := range []string{"batch", "single"} {
		t.Run(later, func(t *testing.T) {
			m := newMachine(t)
			o := publishOther(m, "lk00")
			path := o.lockFile(t)
			b := prepare(t, m, app.LockSelection{Path: path, Keys: o.names})
			p := planLock(t, m, b)
			var newer string
			if later == "batch" {
				newer = prepare(t, m, app.LockSelection{Path: path, Keys: o.names}).Prepared[0].Revision.StagedPath
			} else {
				rev, err := m.app.ResolveInstall(bg, lockRepo)
				must(t, err)
				newer = rev.StagedPath
			}
			_, err := m.app.ApplyPlan(bg, p.Request, p.PlanID)
			if !errors.Is(err, app.ErrLockBatchStale) || !errors.Is(err, app.ErrStagingChanged) {
				t.Fatalf("old plan: %v", err)
			}
			must(t, m.app.DiscardLockBatch(b))
			if _, err := os.Stat(newer); err != nil {
				t.Errorf("discarding the old batch removed the newer copy: %v", err)
			}
			if m.exists(".agents/skills/lk00") {
				t.Error("something was installed")
			}
		})
	}
}

// A batch that another process replaced, or whose machine has an operation
// pending, stops before its next skill: a copy staged then could stand where
// recover has to move a skill back.
func TestABatchStopsWhenAnotherProcessTakesTheStaging(t *testing.T) {
	for _, other := range []string{"replaced", "crashed"} {
		t.Run(other, func(t *testing.T) {
			m := newMachine(t)
			o := publishOther(m, skillNames(3)...)
			path := o.lockFile(t)
			blobs := 0
			m.rebuild(hookGitHub{GitHubPort: m.gh, onBlob: func(string) {
				if blobs++; blobs > 1 {
					return
				}
				first := m.app
				defer func() { m.app = first }()
				state := &dyingState{StateStore: m.state}
				m.rebuildOver(state, nil, &faultyLinks{LinkOps: fsadapter.NewLinkOps(m.p.Guard()), n: 1, crash: true})
				rev, err := m.app.ResolveInstall(bg, lockRepo+"@"+o.names[2])
				must(t, err)
				if other == "replaced" {
					return
				}
				p, err := m.app.PlanInstall(bg, rev, []string{"claude-code"})
				must(t, err)
				func() {
					defer func() { _ = recover() }()
					_, _ = m.app.ApplyPlan(bg, p.Request, p.PlanID)
					t.Error("no crash")
				}()
				must(t, state.release())
			}}, nil)
			_, err := m.app.PrepareLockInstall(bg, app.LockSelection{Path: path, Keys: o.names})
			want := app.ErrLockBatchStale
			if other == "crashed" {
				want = app.ErrOperationPending
			}
			if !errors.Is(err, want) {
				t.Errorf("err = %v, want %v", err, want)
			}
			if blobs != 2 { // the first skill's: to resolve it and to stage it
				t.Errorf("%d files read, want the 2 of the first skill", blobs)
			}
			if other == "crashed" {
				rec, err := m.app.RecoverOperation(bg)
				if err != nil || !rec.V2.Resolved {
					t.Fatalf("recover = %+v, %v", rec, err)
				}
				if m.exists(".agents/skills/" + o.names[2]) {
					t.Error("the interrupted install is still there")
				}
			}
		})
	}
}

func TestADryRunAndADiscardLeaveTheHomeAsItWas(t *testing.T) {
	m := newMachine(t)
	o := publishOther(m, skillNames(2)...)
	before := homeLines(t, m)
	b := prepare(t, m, app.LockSelection{Path: o.lockFile(t), Keys: o.names})
	p := planLock(t, m, b)
	req := p.Request
	req.DryRun = true
	res, err := m.app.ApplyPlan(bg, req, p.PlanID)
	must(t, err)
	if !res.DryRun {
		t.Fatalf("result = %+v", res)
	}
	must(t, m.app.DiscardLockBatch(b))
	if d := homeDiff(before, homeLines(t, m)); d != "" {
		t.Errorf("discard left:\n%s", d)
	}
}

func TestABrokenAgentsLinkRefusesTheBatchAsASingleInstall(t *testing.T) {
	m := newMachine(t)
	o := publishOther(m, "lk00")
	path := o.lockFile(t)
	must(t, os.RemoveAll(m.h.Path(".agents")))
	must(t, os.Symlink(filepath.Join(t.TempDir(), "gone"), m.h.Path(".agents")))
	_, single := m.app.ResolveInstall(bg, lockRepo)
	_, batch := m.app.PrepareLockInstall(bg, app.LockSelection{Path: path, Keys: o.names})
	if !errors.Is(single, app.ErrAgentsLink) || !errors.Is(batch, app.ErrAgentsLink) {
		t.Errorf("single = %v, batch = %v", single, batch)
	}
	if _, err := os.Lstat(filepath.Join(m.h.Root(), ".agents", "skills")); !errors.Is(err, fs.ErrNotExist) && err == nil {
		t.Error("something was created behind the broken link")
	}
}

func TestReadingTheOtherLockRefusesWithATypedError(t *testing.T) {
	m := newMachine(t)
	path := filepath.Join(t.TempDir(), "lock")
	must(t, os.WriteFile(path, []byte(`{"version":2,"skills":{}}`), 0o644))
	_, err := m.app.ReadLockInstall(bg, path)
	var re *app.RefusalError
	if !errors.As(err, &re) || !errors.Is(err, app.ErrForeignLockVersion) {
		t.Errorf("err = %v", err)
	}
}

// The usual new machine: no lock yet. The batch creates it and the undo
// removes it.
func TestALockBatchCreatesTheMissingLockAndUndoRemovesIt(t *testing.T) {
	m := newMachine(t)
	must(t, os.Remove(m.p.SkillsLockFile()))
	o := publishOther(m, "lk00", "lk01")
	path := o.lockFile(t)
	before := homeLines(t, m)
	p := planLock(t, m, prepare(t, m, app.LockSelection{Path: path, Keys: o.names}))
	if !p.Batch.Skills[0].LockCreated {
		t.Errorf("preview = %+v", p.Batch.Skills[0])
	}
	res := m.apply(p)
	if got := lockBytes(t, m); !strings.Contains(got, "lk00") || !strings.Contains(got, "lk01") {
		t.Errorf("lock:\n%s", got)
	}
	u, err := m.app.PlanUndo(bg, res.SnapshotID)
	must(t, err)
	m.apply(u)
	if d := homeDiff(before, homeLines(t, m)); d != "" {
		t.Errorf("undo left:\n%s", d)
	}
}

// A relative path starts where the app runs, not wherever the process is.
func TestTheOtherLockPathMayBeRelative(t *testing.T) {
	m := newMachine(t)
	o := publishOther(m, "lk00")
	raw, err := os.ReadFile(o.lockFile(t))
	must(t, err)
	m.h.WriteFile("work/copy/lock.json", string(raw))
	m.workDir = m.h.Path("work/here")
	m.rebuild(nil, nil)
	for _, path := range []string{"../copy/lock.json", "./../copy/lock.json"} {
		reading, err := m.app.ReadLockInstall(bg, path)
		if err != nil || len(reading.Rows) != 1 || reading.Path != path {
			t.Errorf("ReadLockInstall(%q) = %+v, %v", path, reading, err)
		}
	}
	if _, err := m.app.ReadLockInstall(bg, "lock.json"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a missing relative lock = %v", err)
	}
}

func TestTheOtherLockPathMayStartAtTheHome(t *testing.T) {
	m := newMachine(t)
	o := publishOther(m, "lk00")
	raw, err := os.ReadFile(o.lockFile(t))
	must(t, err)
	m.h.WriteFile("copia/.skill-lock.json", string(raw))
	reading, err := m.app.ReadLockInstall(bg, "~/copia/.skill-lock.json")
	must(t, err)
	if len(reading.Rows) != 1 || reading.Path != "~/copia/.skill-lock.json" {
		t.Errorf("reading = %+v", reading)
	}
}
