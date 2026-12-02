package install_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Deca2242/skillhub/internal/manage/install"
)

// The lock of a project names a skill by its repository, the path of its
// SKILL.md and, usually, the commit it was installed at (docs/design-v3.md
// 6.4). ResolveLocked brings back that exact skill, never another one.

func lockedWorld(t *testing.T) (*world, string, string) {
	t.Helper()
	w := newWorld(t)
	old, _ := w.publish("acme/tools", "main", map[string]string{
		"skills/alpha/SKILL.md": skillMD("alpha", "Old alpha."),
		"skills/beta/SKILL.md":  skillMD("beta", "Beta."),
	})
	tip, _ := w.publish("acme/tools", "main", map[string]string{
		"skills/alpha/SKILL.md": skillMD("alpha", "New alpha."),
		"skills/beta/SKILL.md":  skillMD("beta", "Beta."),
	})
	return w, old, tip
}

func TestResolveLockedRestoresTheRecordedCommitAndPathNotTheTip(t *testing.T) {
	w, old, tip := lockedWorld(t)
	if old == tip {
		t.Fatal("fixture: the two commits are the same")
	}
	res, err := w.resolver().ResolveLocked(context.Background(), install.Locked{
		Key: "alpha", Source: "acme/tools", SourceType: "github", SkillPath: "skills/alpha/SKILL.md", Commit: old,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Commit != old || res.SkillPath != "skills/alpha/SKILL.md" || res.Repo != "acme/tools" {
		t.Fatalf("resolved %+v", res)
	}
	if res.Ref != "" {
		t.Fatalf("a restore never carries a ref, got %q", res.Ref)
	}
	if rev, err := w.preparer().Prepare(context.Background(), res); err != nil || len(rev.FileChanges) != 1 {
		t.Fatalf("prepare: %+v, %v", rev, err)
	}
}

func TestResolveLockedWithoutCommitReadsTheTipAndSaysWhichCommit(t *testing.T) {
	w, _, tip := lockedWorld(t)
	res, err := w.resolver().ResolveLocked(context.Background(), install.Locked{
		Key: "alpha", Source: "acme/tools", SourceType: "github", SkillPath: "skills/alpha/SKILL.md",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Commit != tip || res.Ref != "" {
		t.Fatalf("resolved commit %q ref %q, want the tip %q and no ref", res.Commit, res.Ref, tip)
	}
}

func TestResolveLockedRefusesAPathThatIsNotTheRecordedOne(t *testing.T) {
	w, old, _ := lockedWorld(t)
	// skills/SKILL.md does not exist, but a search below skills/ would find
	// skills/alpha: the lock names an exact path, so that is not it.
	_, err := w.resolver().ResolveLocked(context.Background(), install.Locked{
		Key: "alpha", Source: "acme/tools", SourceType: "github", SkillPath: "skills/SKILL.md", Commit: old,
	})
	if err == nil {
		t.Fatal("a skill at another path was resolved")
	}
	if !errors.Is(err, install.ErrLockedMismatch) && !errors.Is(err, install.ErrNoSkill) && !errors.Is(err, install.ErrAmbiguousSkill) {
		t.Fatalf("error %v", err)
	}
}

func TestResolveLockedRefusesWhenGitHubAnswersAnotherCommit(t *testing.T) {
	w, old, tip := lockedWorld(t)
	r := install.Resolver{GitHub: otherCommit{w.gh, tip}}
	_, err := r.ResolveLocked(context.Background(), install.Locked{
		Key: "alpha", Source: "acme/tools", SourceType: "github", SkillPath: "skills/alpha/SKILL.md", Commit: old,
	})
	if !errors.Is(err, install.ErrLockedMismatch) {
		t.Fatalf("error %v, want ErrLockedMismatch", err)
	}
}

// otherCommit answers every ResolveCommit with commit.
type otherCommit struct {
	install.GitHub
	commit string
}

func (o otherCommit) ResolveCommit(context.Context, string, string) (string, error) {
	return o.commit, nil
}

func TestLockedCheckSaysWhyAnEntryCannotBeRestored(t *testing.T) {
	sha := "0123456789abcdef0123456789abcdef01234567"
	ok := install.Locked{Key: "a", Source: "acme/tools", SourceType: "github", SkillPath: "skills/a/SKILL.md", Commit: sha}
	if err := ok.Check(); err != nil {
		t.Fatalf("a complete GitHub entry: %v", err)
	}
	if err := (install.Locked{Key: "a", Source: "acme/tools", SourceType: "github", SkillPath: "SKILL.md"}).Check(); err != nil {
		t.Fatalf("a root skill without commit: %v", err)
	}
	for name, c := range map[string]struct {
		l      install.Locked
		reason install.Reason
	}{
		"local":       {install.Locked{Key: "a", Source: "./x", SourceType: "local", SkillPath: "SKILL.md"}, install.ReasonSourceType},
		"well-known":  {install.Locked{Key: "a", Source: "example.com", SourceType: "well-known", SkillPath: "SKILL.md"}, install.ReasonSourceType},
		"download":    {install.Locked{Key: "a", Source: "x", SourceType: "download", SkillPath: "SKILL.md"}, install.ReasonSourceType},
		"gitlab":      {install.Locked{Key: "a", Source: "g/x", SourceType: "gitlab", SkillPath: "SKILL.md"}, install.ReasonSourceType},
		"git":         {install.Locked{Key: "a", Source: "g/x", SourceType: "git", SkillPath: "SKILL.md"}, install.ReasonSourceType},
		"no source":   {install.Locked{Key: "a", SourceType: "github", SkillPath: "SKILL.md"}, install.ReasonIncomplete},
		"no path":     {install.Locked{Key: "a", Source: "acme/tools", SourceType: "github"}, install.ReasonIncomplete},
		"not a skill": {install.Locked{Key: "a", Source: "acme/tools", SourceType: "github", SkillPath: "skills/a/README.md"}, install.ReasonIncomplete},
		"bad commit":  {install.Locked{Key: "a", Source: "acme/tools", SourceType: "github", SkillPath: "SKILL.md", Commit: "main"}, install.ReasonIncomplete},
		"bad repo":    {install.Locked{Key: "a", Source: "not a repo", SourceType: "github", SkillPath: "SKILL.md"}, install.ReasonIncomplete},
		"escaping":    {install.Locked{Key: "a", Source: "acme/tools", SourceType: "github", SkillPath: "../x/SKILL.md"}, install.ReasonIncomplete},
		"dot dot":     {install.Locked{Key: "a", Source: "acme/tools", SourceType: "github", SkillPath: "skills/../beta/SKILL.md"}, install.ReasonIncomplete},
		"dot":         {install.Locked{Key: "a", Source: "acme/tools", SourceType: "github", SkillPath: "skills/./beta/SKILL.md"}, install.ReasonIncomplete},
		"doubled":     {install.Locked{Key: "a", Source: "acme/tools", SourceType: "github", SkillPath: "skills//beta/SKILL.md"}, install.ReasonIncomplete},
		"absolute":    {install.Locked{Key: "a", Source: "acme/tools", SourceType: "github", SkillPath: "/skills/beta/SKILL.md"}, install.ReasonIncomplete},
	} {
		err := c.l.Check()
		var ne *install.NotRestorableError
		if !errors.Is(err, install.ErrNotRestorable) || !errors.As(err, &ne) || ne.Reason != c.reason {
			t.Errorf("%s: error %v, want reason %q", name, err, c.reason)
		}
	}
}

// The path of the lock is the only thing that tells a root SKILL.md from the
// one skill a repository has below it: Resolve of the whole repository finds
// skills/beta and the comparison with the recorded path is what refuses it.
func TestResolveLockedRefusesTheOnlySkillOfARepositoryWhenTheLockNamesTheRoot(t *testing.T) {
	w := newWorld(t)
	commit, _ := w.publish("acme/solo", "main", map[string]string{"skills/beta/SKILL.md": skillMD("beta", "Beta.")})
	_, err := w.resolver().ResolveLocked(context.Background(), install.Locked{
		Key: "beta", Source: "acme/solo", SourceType: "github", SkillPath: "SKILL.md", Commit: commit,
	})
	if !errors.Is(err, install.ErrLockedMismatch) {
		t.Fatalf("error %v, want ErrLockedMismatch", err)
	}
}
