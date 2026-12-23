package install_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Deca2242/skillhub/internal/manage/engine"
)

// linkAgents moves ~/.agents away and leaves a link to dest at its place;
// dest "" means the folder itself. It returns the folder's new path.
func (s *site) linkAgents(dest string) string {
	s.t.Helper()
	agents := filepath.Dir(s.p.StoreDir())
	moved := agents + ".real"
	must(s.t, os.Rename(agents, moved))
	if dest == "" {
		dest = moved
	}
	must(s.t, os.Symlink(dest, agents))
	return moved
}

// TestInstallAcceptsALinkedAgentsFolderWithoutAStore: a user may keep
// ~/.agents elsewhere, and the engine creates the missing store through the
// link.
func TestInstallAcceptsALinkedAgentsFolderWithoutAStore(t *testing.T) {
	s := newSite(t, false)
	s.publish("acme/tool", "main", tool)
	rev := s.review("acme/tool")
	must(t, os.RemoveAll(s.p.StoreDir()))
	moved := s.linkAgents("")

	pr, err := s.planner().Install(rev, nil)
	if err != nil {
		t.Fatalf("Install = %v", err)
	}
	if _, err := s.engine().Apply(t.Context(), pr.Plan); err != nil {
		t.Fatalf("Apply = %v", err)
	}
	if !exists(t, filepath.Join(moved, "skills", rev.Resolved.Key, "SKILL.md")) {
		t.Error("the skill is not in the linked folder")
	}
}

// TestInstallRefusesAnAgentsLinkThatLeadsToNoFolder: a broken link, a cycle
// or a link to a file is told as such, and nothing is written.
func TestInstallRefusesAnAgentsLinkThatLeadsToNoFolder(t *testing.T) {
	for name, dest := range map[string]func(agents string) string{
		"broken": func(a string) string { return a + ".gone" },
		"cycle":  func(a string) string { return a },
		"file": func(a string) string {
			must(t, os.WriteFile(a+".file", []byte("x"), 0o644))
			return a + ".file"
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, false)
			s.publish("acme/tool", "main", tool)
			rev := s.review("acme/tool")
			agents := filepath.Dir(s.p.StoreDir())
			s.linkAgents(dest(agents))
			before := s.everything()

			pr, err := s.planner().Install(rev, nil)

			if !errors.Is(err, engine.ErrAgentsLink) || len(pr.Plan.Steps) != 0 {
				t.Errorf("Install = %d steps, %v; want none and ErrAgentsLink", len(pr.Plan.Steps), err)
			}
			sameHome(t, "refused plan", before, s.everything())
		})
	}
}

// TestInstallAcceptsALinkedStoreFolder: when ~/.agents/skills is a symlink
// to a directory, installing works through it and preserves the symlink.
func TestInstallAcceptsALinkedStoreFolder(t *testing.T) {
	s := newSite(t, false)
	s.publish("acme/tool", "main", tool)
	rev := s.review("acme/tool")
	store := s.p.StoreDir()
	moved := store + ".real"
	must(t, os.Rename(store, moved))
	must(t, os.Symlink(moved, store))

	pr, err := s.planner().Install(rev, targets)
	if err != nil {
		t.Fatalf("Install = %v", err)
	}
	if _, err := s.engine().Apply(t.Context(), pr.Plan); err != nil {
		t.Fatalf("Apply = %v", err)
	}
	if info, err := os.Lstat(store); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("store symlink lost: %v, %v", info, err)
	}
	if !exists(t, filepath.Join(moved, rev.Resolved.Key, "SKILL.md")) {
		t.Error("the skill is not in the linked store folder")
	}
}

// TestInstallRefusesAStoreLinkThatLeadsToNoFolder: a broken, cyclic or
// non-directory store symlink fails with engine.ErrAgentsLink and writes nothing.
func TestInstallRefusesAStoreLinkThatLeadsToNoFolder(t *testing.T) {
	for name, dest := range map[string]func(store string) string{
		"broken": func(st string) string { return st + ".gone" },
		"cycle":  func(st string) string { return st },
		"file": func(st string) string {
			must(t, os.WriteFile(st+".file", []byte("x"), 0o644))
			return st + ".file"
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, false)
			s.publish("acme/tool", "main", tool)
			rev := s.review("acme/tool")
			store := s.p.StoreDir()
			must(t, os.RemoveAll(store))
			must(t, os.Symlink(dest(store), store))
			before := s.everything()

			pr, err := s.planner().Install(rev, nil)

			if !errors.Is(err, engine.ErrAgentsLink) || len(pr.Plan.Steps) != 0 {
				t.Errorf("Install = %d steps, %v; want none and ErrAgentsLink", len(pr.Plan.Steps), err)
			}
			sameHome(t, "refused plan", before, s.everything())
		})
	}
}
