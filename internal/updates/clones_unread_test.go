package updates_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
	"github.com/Deca2242/skillhub/internal/updates"
)

func TestCheckClonesPartialKeepsReadableClonesAndReportsUnread(t *testing.T) {
	cf := newCloneFixture(t)
	st := cf.status()
	cf.publishRemote(st.Head, cloneV2)
	bad := ports.Unreadable{Path: cf.home.Path(".claude/skills/bad-clone"), Err: errors.New("permission denied")}

	cf.extend = func(d *updates.Deps) {
		d.Git = cf.git
		d.ClonesPartial = func(context.Context) ([]updates.Clone, []ports.Unreadable, error) {
			return []updates.Clone{
				{Root: cf.root, Skills: []string{cloneSkill}},
				{Root: cf.root, Skills: []string{cloneSkill}},
			}, []ports.Unreadable{bad}, nil
		}
	}
	svc := cf.service()

	report, err := svc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check error = %v", err)
	}
	if report.Failed() {
		t.Errorf("report.Failed() = true, want false for unread warning alone")
	}
	if len(report.Unread) != 1 || report.Unread[0].Path != bad.Path {
		t.Errorf("report.Unread = %+v, want [%+v]", report.Unread, bad)
	}
	if len(report.Targets) != 1 || report.Targets[0].Target != cloneTarget || report.Targets[0].Outcome != updates.CheckUpdateAvailable {
		t.Errorf("report.Targets = %+v, want single deduplicated %s update_available", report.Targets, cloneTarget)
	}
}

func TestCheckClonesPartialRequiresGit(t *testing.T) {
	f := newFixture(t)
	p := f.home.Paths()
	files := fsadapter.NewFileOps(p.Guard())
	_, err := updates.New(updates.Deps{
		Paths: p, Files: files, Dirs: fsadapter.NewScanner(p.Guard()), Lock: skillslock.New(p, files),
		State: f.state, GitHub: fakes.NewGitHub(), Clock: f.clock,
		ClonesPartial: func(context.Context) ([]updates.Clone, []ports.Unreadable, error) { return nil, nil, nil },
	})
	if !errors.Is(err, updates.ErrMissingDependency) {
		t.Fatalf("updates.New without Git = %v, want ErrMissingDependency", err)
	}
}

func TestCheckClonesFallbackStillWorksWithoutClonesPartial(t *testing.T) {
	cf := newCloneFixture(t)
	st := cf.status()
	cf.publishRemote(st.Head, cloneV2)

	report, err := cf.svc.Check(context.Background())
	if err != nil || report.Failed() || len(report.Unread) != 0 {
		t.Fatalf("Check = %+v, %v", report, err)
	}
	if !slices.ContainsFunc(report.Targets, func(tc updates.TargetCheck) bool {
		return tc.Target == cloneTarget && tc.Outcome == updates.CheckUpdateAvailable
	}) {
		t.Errorf("report.Targets = %+v, want %s update_available", report.Targets, cloneTarget)
	}
}
