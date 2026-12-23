package fs_test

import (
	"errors"
	iofs "io/fs"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/shared/contenthash"
	"github.com/Deca2242/skillhub/internal/shared/paths"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
)

// newSourceOps builds the adapter under test; the Linux tests swap it to run
// stageSharedTests through the confinement macOS uses.
var newSourceOps = fsadapter.NewSourceOps

var stageSharedTests = map[string]func(*testing.T){
	"npx rules":      TestStageCopiesWithTheRulesOfNpx,
	"internal links": TestStageCopiesInternalLinksAsRealFiles,
	"escaping links": TestStageRejectsEscapingLinks,
	"refusals":       TestStageRefusesWhatItCannotKeep,
	"linked source":  TestStageAcceptsASourceThatIsALink,
}

type srcWorld struct {
	t    *testing.T
	root string
	src  string
	dst  string
	ops  *fsadapter.SourceOps
}

func newSrcWorld(t *testing.T) *srcWorld {
	t.Helper()
	root := t.TempDir()
	w := &srcWorld{t: t, root: root, src: filepath.Join(root, "src", "alpha"), dst: filepath.Join(root, "stage", "alpha"), ops: newSourceOps(paths.NewGuard(""))}
	must(t, os.MkdirAll(w.src, 0o755))
	must(t, os.MkdirAll(filepath.Dir(w.dst), 0o755))
	w.file("SKILL.md", "---\nname: alpha\n---\n# Alpha\n", 0o644)
	return w
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (w *srcWorld) file(rel, content string, mode os.FileMode) {
	p := filepath.Join(w.src, rel)
	must(w.t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(w.t, os.WriteFile(p, []byte(content), mode))
	must(w.t, os.Chmod(p, mode))
}

func (w *srcWorld) link(rel, target string) {
	p := filepath.Join(w.src, rel)
	must(w.t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(w.t, os.Symlink(target, p))
}

func (w *srcWorld) stage() (fsadapter.StagedSkill, error) { return w.ops.StageSkill(w.src, w.dst) }

func (w *srcWorld) walk(dir string) map[string]string {
	out := map[string]string{}
	must(w.t, filepath.WalkDir(dir, func(p string, d iofs.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		info, _ := d.Info()
		switch {
		case d.Type()&iofs.ModeSymlink != 0:
			out[rel] = "LINK"
		case d.IsDir():
			out[rel] = "dir"
		default:
			b, _ := os.ReadFile(p)
			out[rel] = string(b) + "|" + info.Mode().Perm().String()
		}
		return nil
	}))
	return out
}

func TestStageCopiesWithTheRulesOfNpx(t *testing.T) {
	w := newSrcWorld(t)
	w.file("references/guide.md", "# Guide\r\nSome detail.\r\n", 0o644)
	w.file("scripts/run.sh", "#!/bin/sh\n", 0o755)
	w.file("metadata.json", "{}", 0o644)
	w.file("references/metadata.json", "{}", 0o644)
	w.file(".git/config", "x", 0o644)
	w.file("scripts/__pycache__/a.pyc", "x", 0o644)
	w.file("__pypackages__/p/x", "x", 0o644)
	must(t, os.MkdirAll(filepath.Join(w.src, "empty"), 0o755))
	got, err := w.stage()
	must(t, err)
	want := map[string]string{
		"SKILL.md":            "---\nname: alpha\n---\n# Alpha\n|-rw-r--r--",
		"references":          "dir",
		"references/guide.md": "# Guide\r\nSome detail.\r\n|-rw-r--r--", // CRLF kept in the copy
		"scripts":             "dir",
		"scripts/run.sh":      "#!/bin/sh\n|-rwxr-xr-x",
	}
	if d := mapDiff(want, w.walk(w.dst)); d != "" {
		t.Fatal(d)
	}
	tree, err := treehash.Dir(w.dst)
	must(t, err)
	hash, err := contenthash.Dir(w.dst)
	must(t, err)
	if got.TreeSHA != tree.SHA || got.ContentHash != hash || got.Files != 3 {
		t.Fatalf("got %+v, want tree %s hash %s", got, tree.SHA, hash)
	}
	want2 := contenthash.Hash([]contenthash.File{
		{Path: "SKILL.md", Content: []byte("---\nname: alpha\n---\n# Alpha\n")},
		{Path: "references/guide.md", Content: []byte("# Guide\nSome detail.\n")},
		{Path: "scripts/run.sh", Content: []byte("#!/bin/sh\n")},
	})
	if got.ContentHash != want2 {
		t.Fatalf("content hash %s, want %s", got.ContentHash, want2)
	}
}

func mapDiff(want, got map[string]string) string {
	for k, v := range want {
		if got[k] != v {
			return "for " + k + ": want " + v + ", got " + got[k]
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			return "unexpected " + k
		}
	}
	return ""
}

func TestStageCopiesInternalLinksAsRealFiles(t *testing.T) {
	w := newSrcWorld(t)
	w.file("docs/a.md", "A\n", 0o644)
	w.link("alias.md", "docs/a.md")
	w.link("docs/up.md", "../SKILL.md")
	w.link("dirlink", "docs")
	_, err := w.stage()
	must(t, err)
	got := w.walk(w.dst)
	for _, k := range []string{"alias.md", "docs/up.md", "dirlink/a.md"} {
		if v, ok := got[k]; !ok || v == "LINK" || v == "dir" {
			t.Fatalf("%s: %q", k, v)
		}
	}
	if got["dirlink"] != "dir" {
		t.Fatal("the linked folder was not copied as a folder")
	}
}

func TestStageRejectsEscapingLinks(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret")
	must(t, os.WriteFile(outside, []byte("secret"), 0o600))
	cases := map[string]struct {
		setup func(w *srcWorld)
		want  error
	}{
		"parent":          {func(w *srcWorld) { w.link("x", "../../../../etc/passwd") }, fsadapter.ErrSourceLinkEscapes},
		"sibling":         {func(w *srcWorld) { w.link("x", "../beta") }, fsadapter.ErrSourceLinkEscapes},
		"absolute":        {func(w *srcWorld) { w.link("x", outside) }, fsadapter.ErrSourceLinkEscapes},
		"absolute inside": {func(w *srcWorld) { w.link("x", filepath.Join(w.src, "SKILL.md")) }, fsadapter.ErrSourceLinkEscapes},
		"deep dotdot":     {func(w *srcWorld) { w.file("d/e/f", "1", 0o644); w.link("d/e/x", "../../../beta") }, fsadapter.ErrSourceLinkEscapes},
		"chain":           {func(w *srcWorld) { w.link("a", "b"); w.link("b", "../out") }, fsadapter.ErrSourceLinkEscapes},
		"broken":          {func(w *srcWorld) { w.link("x", "nowhere") }, fsadapter.ErrSourceBrokenLink},
		"loop":            {func(w *srcWorld) { w.link("a", "b"); w.link("b", "a") }, fsadapter.ErrSourceBrokenLink},
		"folder cycle":    {func(w *srcWorld) { w.file("d/f", "1", 0o644); w.link("d/up", "..") }, fsadapter.ErrSourceCycle},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := newSrcWorld(t)
			c.setup(w)
			_, err := w.stage()
			if !errors.Is(err, c.want) {
				t.Fatalf("want %v, got %v", c.want, err)
			}
			if _, err := os.Lstat(w.dst); err == nil {
				t.Fatal("a partial copy was left")
			}
		})
	}
	if b, _ := os.ReadFile(outside); string(b) != "secret" {
		t.Fatal("outside changed")
	}
}

func TestStageRefusesWhatItCannotKeep(t *testing.T) {
	t.Run("fifo", func(t *testing.T) {
		w := newSrcWorld(t)
		must(t, unix.Mkfifo(filepath.Join(w.src, "pipe"), 0o644))
		if _, err := w.stage(); !errors.Is(err, fsadapter.ErrSourceUnsupported) {
			t.Fatalf("got %v", err)
		}
		if _, err := os.Lstat(w.dst); err == nil {
			t.Fatal("a partial copy was left")
		}
	})
	t.Run("no SKILL.md", func(t *testing.T) {
		w := newSrcWorld(t)
		must(t, os.Remove(filepath.Join(w.src, "SKILL.md")))
		w.file("other.md", "x", 0o644)
		if _, err := w.stage(); !errors.Is(err, fsadapter.ErrSourceNoSkillMD) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("destination exists", func(t *testing.T) {
		w := newSrcWorld(t)
		must(t, os.Mkdir(w.dst, 0o755))
		if _, err := w.stage(); !errors.Is(err, iofs.ErrExist) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("forbidden source", func(t *testing.T) {
		w := newSrcWorld(t)
		w.ops = fsadapter.NewSourceOps(paths.NewGuard(filepath.Join(w.root, "src")))
		if _, err := w.stage(); !errors.Is(err, paths.ErrForbidden) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("too many files", func(t *testing.T) {
		w := newSrcWorld(t)
		w.ops = fsadapter.NewSourceOpsWithHooks(paths.NewGuard(""), fsadapter.SourceHooks{MaxFiles: 3})
		for _, n := range []string{"a", "b", "c"} {
			w.file(n, "x", 0o644)
		}
		if _, err := w.stage(); !errors.Is(err, fsadapter.ErrSourceTooLarge) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("too many bytes, over several files", func(t *testing.T) {
		w := newSrcWorld(t)
		w.ops = fsadapter.NewSourceOpsWithHooks(paths.NewGuard(""), fsadapter.SourceHooks{MaxBytes: 10})
		w.file("SKILL.md", "123456", 0o644)
		w.file("b", "123456", 0o644)
		if _, err := w.stage(); !errors.Is(err, fsadapter.ErrSourceTooLarge) {
			t.Fatalf("got %v", err)
		}
		if _, err := os.Lstat(w.dst); err == nil {
			t.Fatal("a failed copy was left behind")
		}
	})
	t.Run("one file over the byte limit", func(t *testing.T) {
		w := newSrcWorld(t)
		w.ops = fsadapter.NewSourceOpsWithHooks(paths.NewGuard(""), fsadapter.SourceHooks{MaxBytes: 10})
		w.file("SKILL.md", "12345678901", 0o644)
		if _, err := w.stage(); !errors.Is(err, fsadapter.ErrSourceTooLarge) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("exactly the byte limit is accepted", func(t *testing.T) {
		w := newSrcWorld(t)
		w.ops = fsadapter.NewSourceOpsWithHooks(paths.NewGuard(""), fsadapter.SourceHooks{MaxBytes: 10})
		w.file("SKILL.md", "12345", 0o644)
		w.file("b", "12345", 0o644)
		if _, err := w.stage(); err != nil {
			t.Fatalf("got %v", err)
		}
	})
}

func TestStageAcceptsASourceThatIsALink(t *testing.T) {
	w := newSrcWorld(t)
	via := filepath.Join(w.root, "via")
	must(t, os.Symlink(w.src, via))
	w.src = via
	if _, err := w.stage(); err != nil {
		t.Fatal(err)
	}
}
