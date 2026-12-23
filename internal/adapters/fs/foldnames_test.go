package fs_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/shared/paths"
)

// These are the rules a volume that ignores case needs; they are plain string
// and stat logic, so both systems run them.
func TestFoldedNamesThatAVolumeMayTreatAsGit(t *testing.T) {
	for name, want := range map[string]bool{
		".git": true, ".GIT": true, ".Git": true, ".g\u200cit": true, "\ufeff.git": true,
		"git": false, ".gitignore": false, ".gıt": false,
	} {
		if got := fsadapter.FoldsToGitForTest(name); got != want {
			t.Errorf("%q = %t, want %t", name, got, want)
		}
	}
}

func TestSpellingsOfAnExcludedNameAreAmbiguous(t *testing.T) {
	for _, c := range []struct {
		name  string
		isDir bool
		want  bool
	}{
		{".GIT", true, true}, {"Metadata.JSON", false, true}, {"__PyCache__", true, true},
		{".git", true, false}, {"metadata.json", false, false}, {"SKILL.md", false, false},
	} {
		if got := fsadapter.AmbiguousExcludedForTest(c.name, c.isDir); got != c.want {
			t.Errorf("%q = %t, want %t", c.name, got, c.want)
		}
	}
}

func TestLinkReachingTheSkillUnderAnotherSpellingIsRefused(t *testing.T) {
	base := t.TempDir()
	base, err := filepath.EvalSymlinks(base)
	mustNoErr(t, "resolve", err)
	skills := filepath.Join(base, "skills")
	mustNoErr(t, "mkdir", os.MkdirAll(filepath.Join(skills, "alpha"), 0o755))
	mustNoErr(t, "mkdir", os.MkdirAll(filepath.Join(skills, "beta"), 0o755))
	mustNoErr(t, "alias", os.Symlink("skills", filepath.Join(base, "alias")))
	skill := filepath.Join(skills, "alpha")
	guard := paths.NewGuard("")

	err = fsadapter.AliasedLinkForTest(guard, skills, filepath.Join(base, "alias", "alpha"), skill)
	if !errors.Is(err, fsadapter.ErrProjectScopeUnproven) {
		t.Errorf("another spelling = %v, want ErrProjectScopeUnproven", err)
	}
	for _, target := range []string{skill, "alpha", "beta", "missing"} {
		if err := fsadapter.AliasedLinkForTest(guard, skills, target, skill); err != nil {
			t.Errorf("%q = %v, want nil", target, err)
		}
	}
}
