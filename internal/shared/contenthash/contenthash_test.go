package contenthash_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Deca2242/skillhub/internal/shared/contenthash"
	"github.com/Deca2242/skillhub/internal/testsupport"
)

func TestMain(m *testing.M) { testsupport.Main(m) }

// The vectors of docs/research/project-scope.md 4.3, computed with the
// algorithm of npx skills 1.9.x.
func TestHashMatchesTheNpxVectors(t *testing.T) {
	cases := []struct {
		name  string
		files []contenthash.File
		want  string
	}{
		{"no files", nil, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
		{"one file", []contenthash.File{{"SKILL.md", []byte("# hi\n")}},
			"93c36952d8843b33e68ae970ebabcc03e1687c9bb0dd1ecaf357060318952f55"},
		{"two files", []contenthash.File{{"SKILL.md", []byte("a\n")}, {"docs/b.md", []byte("b\n")}},
			"b22c4d22aa319d2924312fa18fcbfedc88fa89c74dbd8f298c683e1caf7b7f24"},
		{"crlf", []contenthash.File{{"SKILL.md", []byte("a\r\n")}},
			"bcefee752f081fde2ae3e8e0659ce73b0a2872fd1727b8ef88df9aaf9b4e2084"},
		{"binary keeps crlf", []contenthash.File{{"x.bin", []byte("a\r\n\x00")}},
			"d6dacbe5a7a57c26dec812cd90f9ec2013952f0045afbde5c6f378a92d44dab7"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := contenthash.Hash(c.files); got != c.want {
				t.Errorf("Hash = %s, want %s", got, c.want)
			}
		})
	}
}

func TestHashDoesNotDependOnTheOrderOfFiles(t *testing.T) {
	a := []contenthash.File{{"SKILL.md", []byte("a\n")}, {"docs/b.md", []byte("b\n")}}
	b := []contenthash.File{a[1], a[0]}
	if contenthash.Hash(a) != contenthash.Hash(b) {
		t.Error("the hash changed with the order of the files")
	}
}

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// The demo skills of docs/research/project-scope.md 8.1 (K0 fixtures).
func TestDirMatchesTheK0Fixtures(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"alpha", map[string]string{
			"SKILL.md":            "---\nname: alpha\ndescription: Demo skill alpha.\n---\n# Alpha\nHello from alpha.\n",
			"references/guide.md": "# Guide\nSome detail.\n",
		}, "24e7c17c65e30b88fde2b19a53703c417cbb59e46a52644db651e897ff39e1dc"},
		{"beta", map[string]string{
			"SKILL.md": "---\nname: beta\ndescription: Demo skill beta.\n---\n# Beta\nHello from beta.\n",
		}, "32a228cb064f51ec6f406bbfbb3dd75874e9a6a867f674ae537acecca7724b2e"},
		{"gamma", map[string]string{
			"SKILL.md": "---\nname: gamma\ndescription: Demo skill gamma.\n---\n# Gamma\n",
		}, "4bfd78539b8b3a950c1e65e93c32c80cc28c2d4d007bd8beea7880b5a61f0acf"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := contenthash.Dir(writeTree(t, c.files))
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("Dir = %s, want %s", got, c.want)
			}
		})
	}
}

func TestDirLeavesOutWhatNpxLeavesOutAtAnyDepth(t *testing.T) {
	base := map[string]string{"SKILL.md": "# hi\n"}
	want, err := contenthash.Dir(writeTree(t, base))
	if err != nil {
		t.Fatal(err)
	}
	extra := map[string]string{
		"SKILL.md":                  "# hi\n",
		"metadata.json":             "{}",
		"docs/metadata.json":        "{}",
		".git/HEAD":                 "ref",
		"a/__pycache__/x.pyc":       "x",
		"a/b/__pypackages__/p/x.py": "x",
	}
	got, err := contenthash.Dir(writeTree(t, extra))
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("excluded files changed the hash: %s, want %s", got, want)
	}
}

func TestDirRefusesALink(t *testing.T) {
	root := writeTree(t, map[string]string{"SKILL.md": "# hi\n"})
	if err := os.Symlink("SKILL.md", filepath.Join(root, "link.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := contenthash.Dir(root); !errors.Is(err, contenthash.ErrNotRegular) {
		t.Errorf("Dir with a link = %v, want ErrNotRegular", err)
	}
}

// When the private development tree is present, the real skills of this
// repository must produce the computedHash that npx skills wrote in its
// skills-lock.json. The public branch has neither, so the test skips there.
func TestDirMatchesTheLockOfThisRepositoryWhenPresent(t *testing.T) {
	repo := filepath.Join("..", "..", "..")
	raw, err := os.ReadFile(filepath.Join(repo, "skills-lock.json"))
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("no skills-lock.json in this tree")
	}
	if err != nil {
		t.Fatal(err)
	}
	var lock struct {
		Skills map[string]struct {
			ComputedHash string `json:"computedHash"`
		} `json:"skills"`
	}
	if err := json.Unmarshal(raw, &lock); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for name, entry := range lock.Skills {
		dir := filepath.Join(repo, ".claude", "skills", name)
		if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
			continue
		}
		got, err := contenthash.Dir(dir)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got != entry.ComputedHash {
			t.Errorf("%s: Dir = %s, lock says %s", name, got, entry.ComputedHash)
		}
		checked++
	}
	if checked == 0 {
		t.Skip("no real skill folder to check")
	}
	t.Logf("checked %d real skills", checked)
}
