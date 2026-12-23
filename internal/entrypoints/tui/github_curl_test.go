package tui_test

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Deca2242/skillhub/internal/adapters/github"
	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/entrypoints/text"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

func setupTUIUncheckedGitHub(t *testing.T, failErr error) *fixture {
	t.Helper()
	f := newFixture(t)
	f.publish("alpha", map[string]string{"SKILL.md": "# Alpha v1\n"})
	f.home.WriteFile(".agents/skills/alpha/SKILL.md", "# Alpha v1\n")
	f.home.Symlink(".claude/skills/alpha", "../../.agents/skills/alpha")
	alphaTree, err := treehash.Dir(f.home.Path(".agents/skills/alpha"))
	if err != nil {
		t.Fatal(err)
	}
	f.home.WriteFile(".agents/.skill-lock.json", fmt.Sprintf(`{
  "version": 3,
  "skills": {
    "alpha": {
      "source": %q,
      "sourceType": "github",
      "sourceUrl": "https://github.com/%s.git",
      "skillPath": "skills/alpha/SKILL.md",
      "skillFolderHash": %q
    }
  }
}
`, repo, repo, alphaTree.SHA))
	f.gh.Fail = func(fakes.Call) error { return failErr }
	return f
}

func setupTUI7FailedWithClone(t *testing.T, withCandidate bool, failErr error) *fixture {
	t.Helper()
	f := newFixture(t)
	lockNames := []string{"s1", "s2", "s3", "s4", "s5", "s6"}
	var lockEntries strings.Builder
	if withCandidate {
		f.publish("upd", map[string]string{"SKILL.md": "---\nname: upd\ndescription: v1\n---\n"})
		f.home.WriteFile(".agents/skills/upd/SKILL.md", "---\nname: upd\ndescription: v1\n---\n")
		f.home.Symlink(".claude/skills/upd", "../../.agents/skills/upd")
		updTree, err := treehash.Dir(f.home.Path(".agents/skills/upd"))
		if err != nil {
			t.Fatal(err)
		}
		f.publish("upd", map[string]string{"SKILL.md": "---\nname: upd\ndescription: v2\n---\n"})
		fmt.Fprintf(&lockEntries, `    "upd": {
      "source": %q,
      "sourceType": "github",
      "sourceUrl": "https://github.com/%s.git",
      "skillPath": "skills/upd/SKILL.md",
      "skillFolderHash": %q
    },
`, repo, repo, updTree.SHA)
	}
	for i, n := range lockNames {
		f.home.WriteFile(".agents/skills/"+n+"/SKILL.md", "---\nname: "+n+"\ndescription: d\n---\n")
		f.home.Symlink(".claude/skills/"+n, "../../.agents/skills/"+n)
		tr, err := treehash.Dir(f.home.Path(".agents/skills/" + n))
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 {
			lockEntries.WriteString(",\n")
		}
		fmt.Fprintf(&lockEntries, `    %q: {
      "source": "acme/fail-%d",
      "sourceType": "github",
      "sourceUrl": "https://github.com/acme/fail-%d.git",
      "skillPath": "skills/%s/SKILL.md",
      "skillFolderHash": %q
    }`, n, i, i, n, tr.SHA)
	}
	f.home.WriteFile(".agents/.skill-lock.json", fmt.Sprintf("{\n  \"version\": 3,\n  \"skills\": {\n%s\n  }\n}\n", lockEntries.String()))

	// Clone skill living in a subdirectory inside a git clone.
	f.home.Mkdir(".claude/skills/clone-repo/.git")
	f.home.WriteFile(".claude/skills/clone-repo/skills/clone-skill/SKILL.md", "---\nname: clone-skill\ndescription: d\n---\n")
	cloneRoot, err := filepath.EvalSymlinks(f.home.Path(".claude/skills/clone-repo"))
	if err != nil {
		t.Fatal(err)
	}
	f.git.AddClone(cloneRoot, ports.CloneStatus{
		Remote:   "https://github.com/acme/clone-repo.git",
		Branch:   "main",
		Upstream: "origin/main",
		Head:     "1111111111111111111111111111111111111111",
		Clean:    true,
	})

	if withCandidate {
		a := f.newApp()
		// First check succeeds only for upd and fails for everything else.
		f.gh.Fail = func(c fakes.Call) error {
			if len(c.Args) > 0 && c.Args[0] == repo {
				return nil
			}
			return failErr
		}
		if _, err := a.Check(t.Context(), app.CheckOptions{}); err != nil {
			t.Fatalf("seed check: %v", err)
		}
	}
	f.gh.Fail = func(c fakes.Call) error {
		if withCandidate && len(c.Args) > 0 && c.Args[0] == repo {
			return nil
		}
		return failErr
	}
	return f
}

func TestTUIUncheckedShowsGitHubReason(t *testing.T) {
	resetAt := time.Date(2026, 12, 22, 17, 15, 0, 0, time.UTC)
	wantTime := resetAt.Local().Format("15:04")

	cases := []struct {
		name string
		lang string
		err  error
		want []string
		deny []string
	}{
		{
			name: "es unauth rate limit",
			lang: "es",
			err:  &github.RateLimitError{ResetAt: resetAt, Unauthenticated: true, Err: ports.ErrRateLimited},
			want: []string{"60", wantTime, "gh auth login"},
		},
		{
			name: "en unauth rate limit",
			lang: "en",
			err:  &github.RateLimitError{ResetAt: resetAt, Unauthenticated: true, Err: ports.ErrRateLimited},
			want: []string{"60", wantTime, "gh auth login"},
		},
		{
			name: "es no tool",
			lang: "es",
			err:  &github.NoToolError{Err: fs.ErrNotExist},
			want: []string{"ni gh ni curl", "gh auth login"},
		},
		{
			name: "en no tool",
			lang: "en",
			err:  &github.NoToolError{Err: fs.ErrNotExist},
			want: []string{"neither gh nor curl", "gh auth login"},
		},
		{
			name: "es plain error stays unchanged",
			lang: "es",
			err:  errors.New("boom sentinel detail"),
			want: []string{"alpha"},
			deny: []string{"boom sentinel detail"},
		},
	}

	for _, tc := range cases {
		for _, width := range []int{80, 100} {
			t.Run(fmt.Sprintf("%s_%d", tc.name, width), func(t *testing.T) {
				text.UseLanguage(tc.lang)
				t.Cleanup(func() { text.UseLanguage("es") })

				f := setupTUIUncheckedGitHub(t, tc.err)
				m := openSized(t, f.newApp(), width, 24)
				pressRun(m, "2")
				pressRun(m, "r")

				got := ansi.Strip(m.View().Content)
				flat := strings.Join(strings.Fields(got), " ")
				for _, w := range tc.want {
					if !strings.Contains(flat, w) {
						t.Errorf("width=%d lang=%s missing %q in:\n%s", width, tc.lang, w, got)
					}
				}
				for _, d := range tc.deny {
					if strings.Contains(flat, d) {
						t.Errorf("width=%d lang=%s unexpected %q in:\n%s", width, tc.lang, d, got)
					}
				}
			})
		}
	}
}

func TestTUIUnchecked7FailedSkillsFitsIn24Lines(t *testing.T) {
	resetAt := time.Date(2026, 12, 22, 17, 15, 0, 0, time.UTC)
	rlErr := &github.RateLimitError{ResetAt: resetAt, Unauthenticated: true, Err: ports.ErrRateLimited}
	noToolErr := &github.NoToolError{Err: fs.ErrNotExist}

	cases := []struct {
		name   string
		lang   string
		tab    string
		err    error
		marker string
	}{
		{"es rate limit", "es", "2 Actualizar", rlErr, "gh auth login"},
		{"en rate limit", "en", "2 Updates", rlErr, "gh auth login"},
		{"es no tool", "es", "2 Actualizar", noToolErr, "ni gh ni curl"},
		{"en no tool", "en", "2 Updates", noToolErr, "neither gh nor curl"},
	}

	for _, tc := range cases {
		for _, withCand := range []bool{false, true} {
			for _, width := range []int{80, 100} {
				label := fmt.Sprintf("%s_cand=%v_w=%d", tc.name, withCand, width)
				t.Run(label, func(t *testing.T) {
					text.UseLanguage(tc.lang)
					t.Cleanup(func() { text.UseLanguage("es") })

					f := setupTUI7FailedWithClone(t, withCand, tc.err)
					m := openSized(t, f.newApp(), width, 24)
					pressRun(m, "2")
					pressRun(m, "r")

					got := ansi.Strip(m.View().Content)
					lines := strings.Split(got, "\n")
					if len(lines) > 24 {
						t.Fatalf("view height = %d lines, want <= 24:\n%s", len(lines), got)
					}
					flat := strings.Join(strings.Fields(got), " ")
					if !strings.Contains(flat, tc.tab) {
						t.Errorf("tabs missing %q:\n%s", tc.tab, got)
					}
					if count := strings.Count(flat, tc.marker); count != 1 {
						t.Errorf("reason marker %q appeared %d times, want 1:\n%s", tc.marker, count, got)
					}
				})
			}
		}
	}

	// Verify a single failing clone skill (subdir inside git clone) shows the reason once.
	t.Run("single failing clone skill shows reason", func(t *testing.T) {
		text.UseLanguage("es")
		f := newFixture(t)
		f.home.Mkdir(".claude/skills/clone-repo/.git")
		f.home.WriteFile(".claude/skills/clone-repo/skills/clone-skill/SKILL.md", "---\nname: clone-skill\ndescription: d\n---\n")
		cloneRoot, err := filepath.EvalSymlinks(f.home.Path(".claude/skills/clone-repo"))
		if err != nil {
			t.Fatal(err)
		}
		f.git.AddClone(cloneRoot, ports.CloneStatus{
			Remote:   "https://github.com/acme/clone-repo.git",
			Branch:   "main",
			Upstream: "origin/main",
			Head:     "1111111111111111111111111111111111111111",
			Clean:    true,
		})
		f.gh.Fail = func(fakes.Call) error { return rlErr }
		m := openSized(t, f.newApp(), 80, 24)
		pressRun(m, "2")
		pressRun(m, "r")

		got := ansi.Strip(m.View().Content)
		flat := strings.Join(strings.Fields(got), " ")
		if !strings.Contains(flat, "clone-skill") {
			t.Fatalf("missing clone-skill in:\n%s", got)
		}
		if count := strings.Count(flat, "gh auth login"); count != 1 {
			t.Fatalf("clone skill should show reason once, got %d:\n%s", count, got)
		}
	})
}
