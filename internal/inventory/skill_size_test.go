package inventory_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	iofs "io/fs"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	fsadapter "github.com/Deca2242/skillhub/internal/adapters/fs"
	"github.com/Deca2242/skillhub/internal/inventory"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/ports"
	"github.com/Deca2242/skillhub/internal/testsupport"
	"github.com/Deca2242/skillhub/internal/testsupport/fakes"
)

type countingFileOps struct {
	ports.FileOps
	reads map[string]int
	fail  func(path string) error
}

func (c *countingFileOps) ReadFile(path string) ([]byte, error) {
	if c.reads != nil {
		c.reads[path]++
	}
	if c.fail != nil {
		if err := c.fail(path); err != nil {
			return nil, err
		}
	}
	return c.FileOps.ReadFile(path)
}

func sizeTestDeps(h *testsupport.Home, files ports.FileOps, lockEntries ...domain.LockEntry) inventory.Deps {
	guard := h.Paths().Guard()
	if files == nil {
		files = fsadapter.NewFileOps(guard)
	}
	return inventory.Deps{
		Paths:  h.Paths(),
		Agents: testAgents,
		Dirs:   fsadapter.NewScanner(guard),
		Files:  files,
		Lock:   fakes.NewSkillsLockStore(lockEntries...),
		Git:    fakes.NewGit(),
	}
}

func TestScanSkillMDRunesAndModelInvocation(t *testing.T) {
	tests := []struct {
		name    string
		content string
		wantOff bool
		wantMB  bool // content has multibyte UTF-8 so runes < bytes
	}{
		{
			name:    "accents and emoji count as runes not bytes",
			content: "---\nname: unicode\ndescription: Guía rápida 🚀\n---\n\n# Título ñ\n\nCafé ✅🎉\n",
			wantOff: false,
			wantMB:  true,
		},
		{
			name:    "without frontmatter counts full content and keeps flag false",
			content: "# Guía sin cabecera\n\nTexto con tildes y emoji: acción 🔥\n",
			wantOff: false,
			wantMB:  true,
		},
		{
			name:    "unclosed frontmatter still counts runes and keeps flag false",
			content: "---\nname: broken\ndisable-model-invocation: true\nSin cierre ñ\n",
			wantOff: false,
			wantMB:  true,
		},
		{
			name:    "invalid yaml frontmatter still counts runes and keeps flag false",
			content: "---\nname: [broken\ndisable-model-invocation: true\n---\nBody\n",
			wantOff: false,
		},
		{
			name:    "disable-model-invocation false",
			content: "---\nname: enabled\ndescription: Allowed\ndisable-model-invocation: false\n---\nBody\n",
			wantOff: false,
		},
		{
			name:    "disable-model-invocation true",
			content: "---\nname: manual\ndescription: Manual only\ndisable-model-invocation: true\n---\nBody\n",
			wantOff: true,
		},
		{
			name:    "disable-model-invocation string true counts as false",
			content: "---\nname: str\ndescription: Quoted bool\ndisable-model-invocation: \"true\"\n---\nBody\n",
			wantOff: false,
		},
		{
			name:    "disable-model-invocation integer counts as false",
			content: "---\nname: num\ndescription: Numeric value\ndisable-model-invocation: 1\n---\nBody\n",
			wantOff: false,
		},
		{
			name:    "disable-model-invocation yes string counts as false",
			content: "---\nname: yes\ndescription: YAML 1.1 style\ndisable-model-invocation: yes\n---\nBody\n",
			wantOff: false,
		},
		{
			name:    "disable-model-invocation list counts as false",
			content: "---\nname: list\ndescription: Sequence\ndisable-model-invocation: [true]\n---\nBody\n",
			wantOff: false,
		},
		{
			name:    "disable-model-invocation null counts as false",
			content: "---\nname: nullval\ndescription: Null value\ndisable-model-invocation: null\n---\nBody\n",
			wantOff: false,
		},
		{
			name:    "empty SKILL.md gives zero and false",
			content: "",
			wantOff: false,
		},
		{
			name:    "crlf content with true flag",
			content: "---\r\nname: crlf\r\ndescription: Windows lines\r\ndisable-model-invocation: true\r\n---\r\nHola ñ\r\n",
			wantOff: true,
			wantMB:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := testsupport.NewHome(t)
			skillPath := h.Path(".agents/skills/demo/SKILL.md")
			h.WriteFile(".agents/skills/demo/SKILL.md", tt.content)
			realPath, err := filepath.EvalSymlinks(skillPath)
			if err != nil {
				t.Fatalf("EvalSymlinks: %v", err)
			}
			reads := map[string]int{}
			files := &countingFileOps{
				FileOps: fsadapter.NewFileOps(h.Paths().Guard()),
				reads:   reads,
			}

			skills, err := inventory.Scan(context.Background(), sizeTestDeps(h, files), nil)
			if err != nil {
				t.Fatalf("Scan: %v", err)
			}
			got := skillNamed(t, skills, "demo")
			wantRunes := utf8.RuneCountInString(tt.content)
			if tt.wantMB && wantRunes >= len(tt.content) {
				t.Fatalf("fixture should have multibyte runes: runes=%d bytes=%d", wantRunes, len(tt.content))
			}
			if got.SkillMDRunes != wantRunes {
				t.Errorf("SkillMDRunes = %d, want %d (bytes=%d)", got.SkillMDRunes, wantRunes, len(tt.content))
			}
			if got.ModelInvocationOff != tt.wantOff {
				t.Errorf("ModelInvocationOff = %v, want %v", got.ModelInvocationOff, tt.wantOff)
			}
			if reads[realPath] != 1 {
				t.Errorf("SKILL.md read %d times, want 1", reads[realPath])
			}
		})
	}
}

func TestScanSkillMDUsesPrimaryFolderWhenCopiesDiffer(t *testing.T) {
	h := testsupport.NewHome(t)
	storeContent := "---\nname: twin\ndescription: From store\ndisable-model-invocation: true\n---\n\n# Short\n"
	copyContent := "---\nname: twin\ndescription: From claude\ndisable-model-invocation: false\n---\n\n# Much longer copy " + strings.Repeat("word ", 40) + "\n"
	h.WriteFile(".agents/skills/twin/SKILL.md", storeContent)
	h.WriteFile(".claude/skills/twin/SKILL.md", copyContent)

	claudeOnlyPrimary := "---\nname: harness\ndescription: From claude\ndisable-model-invocation: false\n---\n\n# Claude copy\n"
	codexSecondary := "---\nname: harness\ndescription: From codex\ndisable-model-invocation: true\n---\n\n# Codex copy " + strings.Repeat("extra ", 30) + "\n"
	h.WriteFile(".claude/skills/harness/SKILL.md", claudeOnlyPrimary)
	h.WriteFile(".codex/skills/harness/SKILL.md", codexSecondary)

	skills, err := inventory.Scan(context.Background(), sizeTestDeps(h, nil), nil)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}

	twin := skillNamed(t, skills, "twin")
	if twin.Description != "From store" {
		t.Fatalf("twin Description = %q, want store primary", twin.Description)
	}
	if twin.SkillMDRunes != utf8.RuneCountInString(storeContent) {
		t.Errorf("twin SkillMDRunes = %d, want %d (store primary)", twin.SkillMDRunes, utf8.RuneCountInString(storeContent))
	}
	if !twin.ModelInvocationOff {
		t.Errorf("twin ModelInvocationOff = false, want true (store primary)")
	}

	harness := skillNamed(t, skills, "harness")
	if harness.Description != "From claude" {
		t.Fatalf("harness Description = %q, want claude primary", harness.Description)
	}
	if harness.SkillMDRunes != utf8.RuneCountInString(claudeOnlyPrimary) {
		t.Errorf("harness SkillMDRunes = %d, want %d (claude primary)", harness.SkillMDRunes, utf8.RuneCountInString(claudeOnlyPrimary))
	}
	if harness.ModelInvocationOff {
		t.Errorf("harness ModelInvocationOff = true, want false (claude primary)")
	}
}

func TestScanSkillMDUnreadableAndMissing(t *testing.T) {
	t.Run("missing lock skill has zero runes and false flag", func(t *testing.T) {
		h := testsupport.NewHome(t)
		skills, err := inventory.Scan(context.Background(), sizeTestDeps(h, nil, lockEntry("ghost", "owner/ghost", zeroSHA)), nil)
		if err != nil {
			t.Fatalf("Scan: %v", err)
		}
		got := skillNamed(t, skills, "ghost")
		if got.SkillMDRunes != 0 || got.ModelInvocationOff {
			t.Errorf("ghost = {runes:%d off:%v}, want {0 false}", got.SkillMDRunes, got.ModelInvocationOff)
		}
	})

	t.Run("missing SKILL.md on read gives zero runes and false flag", func(t *testing.T) {
		h := testsupport.NewHome(t)
		h.WriteFile(".agents/skills/vanished/SKILL.md", "---\nname: vanished\ndisable-model-invocation: true\n---\nBody\n")
		files := &countingFileOps{
			FileOps: fsadapter.NewFileOps(h.Paths().Guard()),
			fail: func(path string) error {
				if strings.HasSuffix(path, "SKILL.md") {
					return iofs.ErrNotExist
				}
				return nil
			},
		}
		skills, err := inventory.Scan(context.Background(), sizeTestDeps(h, files), nil)
		if err != nil {
			t.Fatalf("Scan: %v", err)
		}
		got := skillNamed(t, skills, "vanished")
		if got.SkillMDRunes != 0 || got.ModelInvocationOff {
			t.Errorf("vanished = {runes:%d off:%v}, want {0 false}", got.SkillMDRunes, got.ModelInvocationOff)
		}
	})

	t.Run("unreadable SKILL.md fails closed and leaves zero frontmatter", func(t *testing.T) {
		h := testsupport.NewHome(t)
		h.WriteFile(".agents/skills/locked/SKILL.md", "---\nname: locked\ndisable-model-invocation: true\n---\nSecret\n")
		skillDir := h.Path(".agents/skills/locked")
		realDir, err := filepath.EvalSymlinks(skillDir)
		if err != nil {
			t.Fatalf("EvalSymlinks: %v", err)
		}
		files := &countingFileOps{
			FileOps: fsadapter.NewFileOps(h.Paths().Guard()),
			fail: func(path string) error {
				if path == filepath.Join(realDir, "SKILL.md") {
					return errors.New("permission denied")
				}
				return nil
			},
		}

		skills, err := inventory.Scan(context.Background(), sizeTestDeps(h, files), nil)
		var ie *inventory.IncompleteError
		if !errors.As(err, &ie) || skills != nil {
			t.Fatalf("Scan = %v, %v; want nil, *IncompleteError", skills, err)
		}

		res, err := inventory.ScanPartial(context.Background(), sizeTestDeps(h, files), nil)
		if err != nil {
			t.Fatalf("ScanPartial: %v", err)
		}
		if len(res.Skills) != 0 || len(res.Unread) != 1 || res.Unread[0].Path != skillDir {
			t.Errorf("ScanPartial = skills:%+v unread:%+v, want empty skills and %s unread", res.Skills, res.Unread, skillDir)
		}

		fm, err := inventory.ReadFrontmatter(files, realDir)
		if err == nil || fm != (inventory.Frontmatter{}) {
			t.Errorf("ReadFrontmatter = %+v, %v; want zero Frontmatter and error", fm, err)
		}
	})
}

func TestScanJSONUnchangedByteForByte(t *testing.T) {
	h := testsupport.NewHome(t)
	content := "---\nname: sample\ndescription: Guía rápida 🚀\ndisable-model-invocation: true\n---\n\n# Overview\n\nTexto con ñ y ✅\n"
	h.WriteFile(".agents/skills/sample/SKILL.md", content)

	skills, err := inventory.Scan(context.Background(), sizeTestDeps(h, nil), nil)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	s := skillNamed(t, skills, "sample")
	if s.SkillMDRunes != utf8.RuneCountInString(content) || !s.ModelInvocationOff || len(s.Headings) == 0 {
		t.Fatalf("skill metadata not populated: runes=%d off=%v headings=%v", s.SkillMDRunes, s.ModelInvocationOff, s.Headings)
	}

	got, err := json.MarshalIndent(skills, "", "  ")
	if err != nil {
		t.Fatalf("MarshalIndent: %v", err)
	}
	got = append(got, '\n')

	cleared := make([]domain.Skill, len(skills))
	copy(cleared, skills)
	for i := range cleared {
		cleared[i].Headings = nil
		cleared[i].SkillMDRunes = 0
		cleared[i].ModelInvocationOff = false
	}
	want, err := json.MarshalIndent(cleared, "", "  ")
	if err != nil {
		t.Fatalf("MarshalIndent cleared: %v", err)
	}
	want = append(want, '\n')

	if !bytes.Equal(got, want) {
		t.Fatalf("scan --json bytes changed:\n got:\n%s\nwant:\n%s", got, want)
	}
	for _, leaked := range []string{"skill_md_runes", "SkillMDRunes", "model_invocation_off", "ModelInvocationOff", "disable-model-invocation", "headings", "Overview"} {
		if bytes.Contains(got, []byte(leaked)) {
			t.Errorf("scan --json leaked %q:\n%s", leaked, got)
		}
	}
}
