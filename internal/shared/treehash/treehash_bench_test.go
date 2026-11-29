package treehash_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/shared/treehash"
)

var benchTreeSink treehash.Tree

func BenchmarkDir(b *testing.B) {
	b.Run("small_5_files", func(b *testing.B) {
		root := filepath.Join(b.TempDir(), "small")
		writeBenchFiles(b, root, []fixtureFile{
			{path: "SKILL.md", content: "---\nname: small-skill\ndescription: Small skill\n---\n\n# Small\n", mode: 0o644},
			{path: "README.md", content: strings.Repeat("documentation line\n", 12), mode: 0o644},
			{path: "notes.txt", content: "quick notes\n", mode: 0o644},
			{path: "config.json", content: `{"version":1,"enabled":true}` + "\n", mode: 0o644},
			{path: "run.sh", content: "#!/bin/sh\necho ok\n", mode: 0o755},
		})

		b.ReportAllocs()
		for b.Loop() {
			tree, err := treehash.Dir(root)
			if err != nil {
				b.Fatal(err)
			}
			benchTreeSink = tree
		}
	})

	b.Run("medium_50_files_nested", func(b *testing.B) {
		root := filepath.Join(b.TempDir(), "medium")
		files := make([]fixtureFile, 0, 50)
		files = append(files, fixtureFile{
			path:    "SKILL.md",
			content: "---\nname: medium-skill\ndescription: Medium nested skill\n---\n\n# Medium\n",
			mode:    0o644,
		})
		payload := strings.Repeat("skill content payload line 0123456789\n", 16)
		for i := 1; i < 50; i++ {
			dir := fmt.Sprintf("section-%02d/sub-%02d", i%5, i%3)
			mode := os.FileMode(0o644)
			ext := "md"
			if i%7 == 0 {
				mode = 0o755
				ext = "sh"
			}
			files = append(files, fixtureFile{
				path:    fmt.Sprintf("%s/file-%02d.%s", dir, i, ext),
				content: fmt.Sprintf("# File %02d\n%s", i, payload),
				mode:    mode,
			})
		}
		writeBenchFiles(b, root, files)

		b.ReportAllocs()
		for b.Loop() {
			tree, err := treehash.Dir(root)
			if err != nil {
				b.Fatal(err)
			}
			benchTreeSink = tree
		}
	})

	b.Run("symlinks", func(b *testing.B) {
		root := filepath.Join(b.TempDir(), "symlinks")
		files := []fixtureFile{
			{path: "SKILL.md", content: "---\nname: link-skill\ndescription: Skill with symlinks\n---\n", mode: 0o644},
			{path: "docs/guide.md", content: strings.Repeat("guide line\n", 10), mode: 0o644},
			{path: "docs/reference.md", content: strings.Repeat("ref line\n", 10), mode: 0o644},
			{path: "scripts/build.sh", content: "#!/bin/sh\necho build\n", mode: 0o755},
			{path: "scripts/lib/common.sh", content: "echo common\n", mode: 0o644},
			{path: "SKILL.link.md", link: "SKILL.md"},
			{path: "docs/latest.md", link: "guide.md"},
			{path: "docs/parent-skill.md", link: "../SKILL.md"},
			{path: "scripts/run.sh", link: "build.sh"},
			{path: "scripts/dangling", link: "../missing-target"},
			{path: "links/ref", link: "../docs/reference.md"},
			{path: "links/common", link: "../scripts/lib/common.sh"},
		}
		writeBenchFiles(b, root, files)

		b.ReportAllocs()
		for b.Loop() {
			tree, err := treehash.Dir(root)
			if err != nil {
				b.Fatal(err)
			}
			benchTreeSink = tree
		}
	})
}

func writeBenchFiles(b *testing.B, root string, files []fixtureFile) {
	b.Helper()
	if err := os.MkdirAll(root, 0o755); err != nil {
		b.Fatal(err)
	}
	for _, f := range files {
		abs := filepath.Join(root, filepath.FromSlash(f.path))
		if f.dir {
			if err := os.MkdirAll(abs, 0o755); err != nil {
				b.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			b.Fatal(err)
		}
		if f.link != "" {
			if err := os.Symlink(filepath.FromSlash(f.link), abs); err != nil {
				b.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(abs, []byte(f.content), f.mode); err != nil {
			b.Fatal(err)
		}
		if err := os.Chmod(abs, f.mode); err != nil {
			b.Fatal(err)
		}
	}
}
