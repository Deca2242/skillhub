package install_test

import (
	"errors"
	"os"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/adapters/skillslock"
	"github.com/Deca2242/skillhub/internal/adapters/statefile"
	"github.com/Deca2242/skillhub/internal/data"
	"github.com/Deca2242/skillhub/internal/manage/install"
	"github.com/Deca2242/skillhub/internal/shared/foldname"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

type statSameFile struct {
	*fsadapter.FileOps
	fn func(a, b string) (bool, error)
}

func (s statSameFile) SameFile(a, b string) (bool, error) { return s.fn(a, b) }

func TestInstallLinksCaseSensitivityUsesSameFile(t *testing.T) {
	tests := []struct {
		name      string
		sameFile  func(a, b string) (bool, error)
		wantLinks int
		twoDirs   bool // needs .claude and .Claude apart on disk
	}{
		{
			name:      "non-folding volume keeps .claude and .Claude separate",
			twoDirs:   true,
			sameFile:  func(a, b string) (bool, error) { return a == b, nil },
			wantLinks: 2,
		},
		{
			name: "folding volume merges .claude and .Claude",
			sameFile: func(a, b string) (bool, error) {
				// As on disk, an entry that does not exist yet is never the same.
				if _, err := os.Lstat(a); err != nil {
					return false, nil
				}
				return foldname.Path(a) == foldname.Path(b), nil
			},
			wantLinks: 1,
		},
		{
			name:      "SameFile error does not merge .claude and .Claude",
			twoDirs:   true,
			sameFile:  func(a, b string) (bool, error) { return false, errors.New("stat failed") },
			wantLinks: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newSite(t, true)
			if tt.twoDirs {
				testsupport.RequireCaseSensitive(t, s.home.Root())
			}
			s.home.Mkdir(".Claude/skills")
			s.publish("acme/tool", "main", tool)
			rev := s.review("acme/tool")
			harnesses := []data.Harness{
				{ID: "claude-code", GlobalDir: ".claude/skills", LinkDir: ".claude/skills", ReadsStore: data.No, FollowsLinks: data.Yes, ReadRoots: []data.ReadRoot{{Dir: ".claude/skills", Depth: 1}}},
				{ID: "upper-code", GlobalDir: ".Claude/skills", LinkDir: ".Claude/skills", ReadsStore: data.No, FollowsLinks: data.Yes, ReadRoots: []data.ReadRoot{{Dir: ".Claude/skills", Depth: 1}}},
			}
			files := s.files()
			p := install.NewPlanner(install.Deps{
				Paths:     s.p,
				Harnesses: harnesses,
				Plans:     s.clean(),
				State:     statefile.New(s.p),
				Lock:      skillslock.New(s.p, files),
				Stat:      statSameFile{FileOps: files, fn: tt.sameFile},
				Clock:     s.clock,
				Dirs:      fsadapter.NewScanner(s.p.Guard()),
			})
			prop, err := p.Install(rev, []string{"claude-code", "upper-code"})
			if err != nil {
				t.Fatalf("Install: %v", err)
			}
			if len(prop.Preview.Links) != tt.wantLinks {
				t.Fatalf("links = %d (%+v), want %d", len(prop.Preview.Links), prop.Preview.Links, tt.wantLinks)
			}
		})
	}
}
