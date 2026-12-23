package app_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/background"
	"github.com/Deca2242/skillhub/internal/updates"
)

func lockCloneDir(t *testing.T, dir string) func() {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	unlock := func() { _ = os.Chmod(dir, 0o755) }
	t.Cleanup(unlock)
	return unlock
}

func makeUnreadableClone(t *testing.T, f *fixture, rel string) (string, func()) {
	t.Helper()
	dir := f.home.Path(rel)
	writeTree(t, dir, map[string]string{
		"SKILL.md": "---\nname: hidden-clone\ndescription: hidden\n---\n",
	})
	f.home.WriteFile(filepath.Join(rel, ".git/HEAD"), "ref: refs/heads/main\n")
	return dir, lockCloneDir(t, dir)
}

func TestCheckReportsUnreadableCloneDirectory(t *testing.T) {
	cases := []struct {
		name     string
		readable bool
	}{
		{"only unreadable clone", false},
		{"with a readable clone", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			if tc.readable {
				f.cloneSetup()
			}
			badDir, unlock := makeUnreadableClone(t, f, ".claude/skills/bad-clone")
			unlock()
			before := f.homeTree()
			lockCloneDir(t, badDir)

			res, err := f.app.Check(ctx, app.CheckOptions{})
			if err != nil {
				t.Fatalf("Check error = %v, want nil", err)
			}
			if res.Failed {
				t.Errorf("Check Failed = true, want false for read warning alone")
			}
			if !slices.Contains(unreadPaths(res.Unread), badDir) {
				t.Errorf("Check Unread = %+v, want path %s", res.Unread, badDir)
			}
			if tc.readable {
				i := slices.IndexFunc(res.Report.Targets, func(tc updates.TargetCheck) bool { return tc.Target == cloneTarget })
				if i < 0 || res.Report.Targets[i].Outcome != updates.CheckUpdateAvailable {
					t.Errorf("readable clone result = %+v, want %s update_available", res.Report.Targets, cloneTarget)
				}
			}
			unlock()
			if !maps.Equal(f.homeTree(), before) {
				t.Error("Check changed skills tree on disk")
			}
		})
	}
}

func TestCheckOnReadableMachineHasNoUnreadWarnings(t *testing.T) {
	f := newFixture(t)
	f.cloneSetup()
	res, err := f.app.Check(ctx, app.CheckOptions{})
	if err != nil || res.Failed {
		t.Fatalf("Check = %+v, %v", res, err)
	}
	if len(res.Unread) != 0 {
		t.Errorf("Unread = %+v, want empty", res.Unread)
	}
}

func TestCheckNotifyDoesNotRepeatOnUnreadableClone(t *testing.T) {
	f := newFixture(t)
	badDir, _ := makeUnreadableClone(t, f, ".claude/skills/bad-clone")
	st, err := f.settings.Load()
	if err != nil {
		t.Fatal(err)
	}
	st.Notifications = true
	if err := f.settings.Save(st); err != nil {
		t.Fatal(err)
	}

	opts := app.CheckOptions{
		IfDue:  true,
		Notify: true,
		Message: func(d background.Decision) (string, string) {
			return "skillhub", "unexpected"
		},
	}
	res1, err := f.app.Check(ctx, opts)
	if err != nil || res1.Failed || res1.Notified {
		t.Fatalf("Check #1 = %+v, %v; want Ran=true, Failed=false, Notified=false", res1, err)
	}
	if !slices.Contains(unreadPaths(res1.Unread), badDir) {
		t.Errorf("Check #1 Unread = %+v, want %s", res1.Unread, badDir)
	}
	f.clock.Advance(30 * time.Minute)
	res2, err := f.app.Check(ctx, opts)
	if err != nil || res2.Ran || res2.Notified {
		t.Fatalf("Check #2 = %+v, %v; want not due and no notification", res2, err)
	}
	if got := f.notifier.Sent(); len(got) != 0 {
		t.Errorf("notifier sent %+v, want none", got)
	}
}
