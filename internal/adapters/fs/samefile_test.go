package fs_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/shared/paths"
)

func TestFileOpsSameFileAndRenameRefusal(t *testing.T) {
	base := t.TempDir()
	forbidden := filepath.Join(base, "forbidden")
	mustNoErr(t, "mkdir forbidden", os.MkdirAll(forbidden, 0o755))

	realSkills := filepath.Join(base, "real", "skills")
	mustNoErr(t, "mkdir alpha", os.MkdirAll(filepath.Join(realSkills, "alpha"), 0o755))
	mustNoErr(t, "write alpha", os.WriteFile(filepath.Join(realSkills, "alpha", "SKILL.md"), []byte("alpha\n"), 0o644))
	mustNoErr(t, "mkdir beta", os.MkdirAll(filepath.Join(realSkills, "beta"), 0o755))
	linkedSkills := filepath.Join(base, "linked-skills")
	mustNoErr(t, "symlink parent", os.Symlink(realSkills, linkedSkills))

	ops := fsadapter.NewFileOps(paths.NewGuard(forbidden))
	alphaA := filepath.Join(realSkills, "alpha")
	alphaB := filepath.Join(linkedSkills, "alpha")
	beta := filepath.Join(realSkills, "beta")
	missing := filepath.Join(realSkills, "missing")

	same, err := ops.SameFile(alphaA, alphaB)
	mustNoErr(t, "SameFile alias", err)
	if !same {
		t.Errorf("SameFile(%q, %q) = false, want true", alphaA, alphaB)
	}
	same, err = ops.SameFile(alphaA, beta)
	mustNoErr(t, "SameFile distinct", err)
	if same {
		t.Errorf("SameFile(%q, %q) = true, want false", alphaA, beta)
	}
	same, err = ops.SameFile(alphaA, missing)
	mustNoErr(t, "SameFile missing", err)
	if same {
		t.Errorf("SameFile(%q, %q) = true, want false", alphaA, missing)
	}
	if _, err := ops.SameFile(alphaA, forbidden); !errors.Is(err, paths.ErrForbidden) {
		t.Errorf("SameFile forbidden = %v, want ErrForbidden", err)
	}

	if err := ops.Rename(alphaA, alphaB); !errors.Is(err, fsadapter.ErrSameFile) {
		t.Fatalf("Rename alias = %v, want ErrSameFile", err)
	}
	data, err := os.ReadFile(filepath.Join(alphaA, "SKILL.md"))
	mustNoErr(t, "read alpha after refused Rename", err)
	if string(data) != "alpha\n" {
		t.Errorf("content changed: %q", data)
	}
}
