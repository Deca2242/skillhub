package cli_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Deca2242/skillhub/internal/app"
	"github.com/Deca2242/skillhub/internal/graph/graphtest"
	"github.com/Deca2242/skillhub/internal/shared/domain"
	"github.com/Deca2242/skillhub/internal/shared/treehash"
)

func setupSharedDirMachine(t *testing.T, linkRel, target string) *machine {
	t.Helper()
	m := newMachine(t)
	m.h.WriteFile(".agents/skills/alpha/SKILL.md", graphtest.SkillMD("alpha", "alpha skill"))
	m.h.Symlink(".claude/skills/alpha", "../../.agents/skills/alpha")
	_ = os.RemoveAll(m.h.Path(linkRel))
	m.h.Symlink(linkRel, target)
	return m
}

func assertNoPendingV2(t *testing.T, m *machine) {
	t.Helper()
	if _, err := os.Stat(m.p.OperationV2File()); !os.IsNotExist(err) {
		t.Fatalf("pending operation record at %s: %v", m.p.OperationV2File(), err)
	}
}

func assertCount(t *testing.T, got, want int, label, out string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s = %d, want %d\noutput:\n%s", label, got, want, out)
	}
}

func treeSnapshot(t *testing.T, root, skip string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == skip {
			return filepath.SkipDir
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		b.WriteString(rel + " " + info.Mode().String())
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			b.WriteString(" -> " + target)
		case info.Mode().IsRegular():
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			b.WriteString(" sha256:" + hex.EncodeToString(sum[:]))
		}
		b.WriteByte('\n')
		return nil
	})
	must(t, err)
	return b.String()
}

func TestSharedAgentDirOperations(t *testing.T) {
	t.Run("remove with gemini symlinked to claude", func(t *testing.T) {
		m := setupSharedDirMachine(t, ".gemini/skills", "../.claude/skills")
		before := treeSnapshot(t, m.h.Root(), m.h.Path(".local"))
		lockBefore, err := os.ReadFile(m.p.SkillsLockFile())
		must(t, err)

		shown := m.ok("skills", "remove", "alpha", "--dry-run")
		assertCount(t, strings.Count(shown.stdout, "quitar el enlace "), 1, "unlink steps", shown.stdout)
		for _, want := range []string{"claude-code", "gemini-cli", "opencode"} {
			if !strings.Contains(shown.stdout, want) {
				t.Errorf("dry-run stdout lacks %q:\n%s", want, shown.stdout)
			}
		}
		if strings.Contains(shown.stdout, ".gemini/skills/alpha") {
			t.Errorf("dry-run stdout should not list duplicate alias path:\n%s", shown.stdout)
		}

		pid := planID(t, shown.stdout)
		m.ok("skills", "remove", "alpha", "--yes", "--plan", pid)
		assertNoPendingV2(t, m)
		if m.exists(".agents/skills/alpha") || m.exists(".claude/skills/alpha") {
			t.Fatal("alpha folder or link still exists after remove")
		}
		lockAfter, err := os.ReadFile(m.p.SkillsLockFile())
		must(t, err)
		if string(lockAfter) != string(lockBefore) {
			t.Fatal("lock changed while removing non-lock skill alpha")
		}

		snap := m.lastV2().SnapshotID
		m.approve("undo", "v2:remove", "--to", snap)
		assertNoPendingV2(t, m)
		after := treeSnapshot(t, m.h.Root(), m.h.Path(".local"))
		if after != before {
			var diff []string
			bm, am := map[string]bool{}, map[string]bool{}
			for _, l := range strings.Split(before, "\n") {
				bm[l] = true
			}
			for _, l := range strings.Split(after, "\n") {
				am[l] = true
				if !bm[l] {
					diff = append(diff, "+ "+l)
				}
			}
			for _, l := range strings.Split(before, "\n") {
				if !am[l] {
					diff = append(diff, "- "+l)
				}
			}
			t.Fatalf("disk after undo differs from before remove:\n%s", strings.Join(diff, "\n"))
		}
	})

	t.Run("disable enable and undo with gemini symlinked to claude", func(t *testing.T) {
		m := setupSharedDirMachine(t, ".gemini/skills", "../.claude/skills")
		shown := m.ok("skills", "disable", "alpha", "--dry-run")
		assertCount(t, strings.Count(shown.stdout, "quitar el enlace "), 1, "unlink steps", shown.stdout)
		for _, want := range []string{"claude-code", "gemini-cli", "opencode"} {
			if !strings.Contains(shown.stdout, want) {
				t.Errorf("dry-run stdout lacks %q:\n%s", want, shown.stdout)
			}
		}
		pid := planID(t, shown.stdout)
		m.ok("skills", "disable", "alpha", "--yes", "--plan", pid)
		assertNoPendingV2(t, m)
		if m.exists(".agents/skills/alpha") || m.exists(".claude/skills/alpha") {
			t.Fatal("alpha folder or link still exists after disable")
		}

		// Enable recreates exactly one link.
		enShown := m.ok("skills", "enable", "alpha", "--dry-run")
		assertCount(t, strings.Count(enShown.stdout, "crear el enlace "), 1, "link steps on enable", enShown.stdout)
		m.ok("skills", "enable", "alpha", "--yes", "--plan", planID(t, enShown.stdout))
		assertNoPendingV2(t, m)
		if !m.exists(".agents/skills/alpha/SKILL.md") || !m.exists(".claude/skills/alpha") {
			t.Fatal("enable did not restore alpha folder and link")
		}

		// Undo enable, then undo disable.
		m.approve("undo", "v2:enable", "--to", m.lastV2().SnapshotID)
		assertNoPendingV2(t, m)
		if m.exists(".agents/skills/alpha") {
			t.Fatal("undo enable left alpha active")
		}
		// Find the disable snapshot id.
		a, err := m.newApp()
		must(t, err)
		hist, err := a.History()
		must(t, err)
		var disSnap string
		for _, h := range hist {
			if h.Action == domain.ActionApplied && h.Target == "v2:disable" {
				disSnap = h.SnapshotID
			}
		}
		if disSnap == "" {
			t.Fatal("no disable snapshot found")
		}
		m.approve("undo", "v2:disable", "--to", disSnap)
		assertNoPendingV2(t, m)
		if !m.exists(".agents/skills/alpha/SKILL.md") || !m.exists(".claude/skills/alpha") {
			t.Fatal("undo disable did not restore alpha")
		}
	})

	t.Run("remove group via app with gemini symlinked to claude", func(t *testing.T) {
		m := setupSharedDirMachine(t, ".gemini/skills", "../.claude/skills")
		a, err := m.newApp()
		must(t, err)
		p, err := a.PlanRemoveGroup(bgCtx, domain.DirID(".agents/skills/alpha"))
		must(t, err)
		if len(p.Remove.Links) != 1 {
			t.Fatalf("PlanRemoveGroup links = %d (%+v), want 1", len(p.Remove.Links), p.Remove.Links)
		}
		for _, want := range []string{"claude-code", "gemini-cli", "opencode"} {
			if !slices.Contains(p.Remove.Links[0].Harnesses, want) {
				t.Errorf("group link harnesses %v lacks %s", p.Remove.Links[0].Harnesses, want)
			}
		}
		if _, err := a.ApplyPlan(bgCtx, app.Request{Action: app.ActionRemove, Key: domain.DirID(".agents/skills/alpha"), Group: true}, p.PlanID); err != nil {
			t.Fatalf("Apply group remove: %v", err)
		}
		assertNoPendingV2(t, m)
		if m.exists(".agents/skills/alpha") || m.exists(".claude/skills/alpha") {
			t.Fatal("alpha still exists after group remove")
		}
		snap := m.lastV2().SnapshotID
		m.approve("undo", "v2:remove", "--to", snap)
		assertNoPendingV2(t, m)
		if !m.exists(".agents/skills/alpha/SKILL.md") || !m.exists(".claude/skills/alpha") {
			t.Fatal("undo did not restore alpha")
		}
	})

	t.Run("install with kiro parent symlinked to claude creates one link", func(t *testing.T) {
		m := setupSharedDirMachine(t, ".kiro", ".claude")
		m.publishTool()
		shown := m.ok("skills", "install", "acme/tools", "--to", "claude-code", "--to", "kiro-cli", "--dry-run")
		assertCount(t, strings.Count(shown.stdout, "crear el enlace "), 1, "link steps", shown.stdout)
		if strings.Contains(shown.stdout, ".kiro/skills/tidy") {
			t.Errorf("install dry-run should prefer canonical .claude/skills/tidy:\n%s", shown.stdout)
		}
		pid := planID(t, shown.stdout)
		m.ok("skills", "install", "acme/tools", "--to", "claude-code", "--to", "kiro-cli", "--yes", "--plan", pid)
		assertNoPendingV2(t, m)
		if !m.exists(".claude/skills/tidy") || !m.exists(".agents/skills/tidy/SKILL.md") {
			t.Fatal("install did not create folder and link")
		}
		m.approve("undo", "v2:install", "--to", m.lastV2().SnapshotID)
		assertNoPendingV2(t, m)
		if m.exists(".claude/skills/tidy") || m.exists(".agents/skills/tidy") {
			t.Fatal("undo install left tidy behind")
		}
	})

	t.Run("batch install with kiro parent symlinked to claude creates one link per skill", func(t *testing.T) {
		m := setupSharedDirMachine(t, ".kiro", ".claude")
		m.gh.AddRepo("acme/batch", "main")
		writeTree(t, filepath.Join(m.upstream, "skills", "one"), map[string]string{
			"SKILL.md": "---\nname: one\ndescription: first\n---\nbody\n",
		})
		writeTree(t, filepath.Join(m.upstream, "skills", "two"), map[string]string{
			"SKILL.md": "---\nname: two\ndescription: second\n---\nbody\n",
		})
		m.gh.Commit(t, "acme/batch", "main", m.upstream)
		treeOne, err := treehash.Dir(filepath.Join(m.upstream, "skills", "one"))
		must(t, err)
		treeTwo, err := treehash.Dir(filepath.Join(m.upstream, "skills", "two"))
		must(t, err)
		foreign := filepath.Join(t.TempDir(), "foreign.json")
		must(t, os.WriteFile(foreign, []byte(`{
  "version": 3,
  "skills": {
    "one": {
      "source": "acme/batch",
      "sourceType": "github",
      "sourceUrl": "https://github.com/acme/batch.git",
      "skillPath": "skills/one/SKILL.md",
      "skillFolderHash": "`+treeOne.SHA+`"
    },
    "two": {
      "source": "acme/batch",
      "sourceType": "github",
      "sourceUrl": "https://github.com/acme/batch.git",
      "skillPath": "skills/two/SKILL.md",
      "skillFolderHash": "`+treeTwo.SHA+`"
    }
  }
}`), 0o600))
		shown := m.ok("skills", "install", "--from-lock", foreign, "--to", "claude-code", "--to", "kiro-cli", "--dry-run")
		assertCount(t, strings.Count(shown.stdout, "crear el enlace "), 2, "batch link steps", shown.stdout)
		if strings.Contains(shown.stdout, ".kiro/skills/") {
			t.Errorf("batch install should prefer canonical .claude/skills:\n%s", shown.stdout)
		}
		m.ok("skills", "install", "--from-lock", foreign, "--to", "claude-code", "--to", "kiro-cli", "--yes", "--plan", planID(t, shown.stdout))
		assertNoPendingV2(t, m)
		m.approve("undo", "v2:install", "--to", m.lastV2().SnapshotID)
		assertNoPendingV2(t, m)
		if m.exists(".agents/skills/one") || m.exists(".agents/skills/two") {
			t.Fatal("undo batch left skills behind")
		}
	})

	t.Run("link refuses when already linked via shared kiro dir", func(t *testing.T) {
		m := setupSharedDirMachine(t, ".kiro/skills", "../.claude/skills")
		r := m.run("", "skills", "link", "alpha", "--to", "kiro-cli", "--dry-run")
		if r.code != 2 || !strings.Contains(r.stderr, "ya enlaza") {
			t.Fatalf("expected already-linked refusal, got exit %d stderr=%q", r.code, r.stderr)
		}
		assertNoPendingV2(t, m)
	})

	t.Run("unlink and undo via shared kiro dir", func(t *testing.T) {
		m := setupSharedDirMachine(t, ".kiro/skills", "../.claude/skills")
		shown := m.ok("skills", "unlink", "alpha", "--from", "kiro-cli", "--dry-run")
		assertCount(t, strings.Count(shown.stdout, "quitar el enlace "), 1, "unlink steps", shown.stdout)
		m.ok("skills", "unlink", "alpha", "--from", "kiro-cli", "--yes", "--plan", planID(t, shown.stdout))
		assertNoPendingV2(t, m)
		if m.exists(".claude/skills/alpha") {
			t.Fatal("link still exists after unlink via shared dir")
		}
		m.approve("undo", "v2:unlink", "--to", m.lastV2().SnapshotID)
		assertNoPendingV2(t, m)
		if !m.exists(".claude/skills/alpha") {
			t.Fatal("undo did not restore link")
		}
	})

	t.Run("doctor fix broken link with gemini symlinked to claude", func(t *testing.T) {
		m := setupSharedDirMachine(t, ".gemini/skills", "../.claude/skills")
		m.h.Symlink(".claude/skills/ghost", "../../.agents/skills/ghost")
		a, err := m.newApp()
		must(t, err)
		findings, err := a.Doctor(bgCtx)
		must(t, err)
		var broken []string
		for _, f := range findings {
			if f.Kind == "broken_link" && strings.Contains(f.ID, "ghost") {
				broken = append(broken, f.ID)
			}
		}
		if len(broken) != 1 {
			t.Fatalf("broken_link findings for ghost = %v, want 1", broken)
		}
		shown := m.ok("doctor", "fix", broken[0], "--repair", "delete_link", "--dry-run")
		assertCount(t, strings.Count(shown.stdout, "quitar el enlace "), 1, "doctor fix unlink steps", shown.stdout)
		m.ok("doctor", "fix", broken[0], "--repair", "delete_link", "--yes", "--plan", planID(t, shown.stdout))
		assertNoPendingV2(t, m)
		if m.exists(".claude/skills/ghost") {
			t.Fatal("ghost link still exists after doctor fix")
		}
		m.approve("undo", "v2:repair-delete-link", "--to", m.lastV2().SnapshotID)
		assertNoPendingV2(t, m)
		if !m.exists(".claude/skills/ghost") {
			t.Fatal("undo doctor fix did not restore ghost link")
		}
	})

	t.Run("doctor adoption names the agent that shares the folder", func(t *testing.T) {
		m := newMachine(t)
		m.h.WriteFile(".claude/skills/solo/SKILL.md", graphtest.SkillMD("solo", "solo skill"))
		_ = os.RemoveAll(m.h.Path(".kiro/skills"))
		m.h.Symlink(".kiro/skills", "../.claude/skills")
		a, err := m.newApp()
		must(t, err)
		findings, err := a.Doctor(bgCtx)
		must(t, err)
		i := slices.IndexFunc(findings, func(f app.Finding) bool { return f.Kind == "unmanaged_skill" && strings.Contains(f.ID, "solo") })
		if i < 0 {
			t.Fatalf("no unmanaged_skill finding for solo in %+v", findings)
		}
		shown := m.ok("doctor", "fix", findings[i].ID, "--dry-run")
		assertLineContains(t, shown.stdout, "Destinos: ", "claude-code", "kiro-cli")
	})

	t.Run("doctor enable and link names the agent that shares the folder", func(t *testing.T) {
		m := setupSharedDirMachine(t, ".kiro/skills", "../.claude/skills")
		m.approve("skills", "disable", "alpha")
		m.h.Symlink(".claude/skills/alpha", "../../.agents/skills/other")
		shown := m.ok("doctor", "fix", "broken_link:.claude/skills/alpha", "--repair", "enable_and_link", "--dry-run")
		assertLineContains(t, shown.stdout, "Destinos: ", "claude-code", "kiro-cli", "opencode")
	})

	t.Run("doctor fix of a broken link in a subfolder names no agent without sharing", func(t *testing.T) {
		m := newMachine(t)
		m.h.Symlink(".claude/skills/sub/ghost", "../../../.agents/skills/ghost")
		shown := m.ok("doctor", "fix", "broken_link:.claude/skills/sub/ghost", "--repair", "delete_link", "--dry-run")
		if strings.Contains(shown.stdout, "Destinos: ") {
			t.Errorf("the plan names targets the folder does not have:\n%s", shown.stdout)
		}
	})

	t.Run("adopt-off with gemini symlinked to claude", func(t *testing.T) {
		m := setupSharedDirMachine(t, ".gemini/skills", "../.claude/skills")
		shown := m.ok("skills", "adopt-off", "--dry-run")
		if n := strings.Count(shown.stdout, ".gemini/skills/"); n != 0 {
			t.Errorf("adopt-off stdout listed alias .gemini/skills/ %d times:\n%s", n, shown.stdout)
		}
		m.ok("skills", "adopt-off", "--yes", "--plan", planID(t, shown.stdout))
		assertNoPendingV2(t, m)
		m.approve("undo", "v2:adopt-off", "--to", m.lastV2().SnapshotID)
		assertNoPendingV2(t, m)
	})

	t.Run("copy to project with symlinked .claude refuses cleanly", func(t *testing.T) {
		m := setupSharedDirMachine(t, ".gemini/skills", "../.claude/skills")
		proj := t.TempDir()
		must(t, os.MkdirAll(filepath.Join(proj, ".agents", "skills"), 0o755))
		must(t, os.Symlink(".agents", filepath.Join(proj, ".claude")))
		m.workDir = proj
		r := m.run("", "skills", "copy", "alpha", "--from", "global", "--dry-run")
		if r.code == 0 {
			t.Fatalf("expected copy to refuse symlinked project .claude dir, got stdout:\n%s", r.stdout)
		}
		assertNoPendingV2(t, m)
	})

	t.Run("B1 unlink from claude names shared kiro-cli everywhere and warns", func(t *testing.T) {
		m := setupSharedDirMachine(t, ".kiro/skills", "../.claude/skills")
		shown := m.ok("skills", "unlink", "alpha", "--from", "claude-code", "--dry-run")
		assertLineContains(t, shown.stdout, "/.claude/skills/alpha →", "claude-code", "kiro-cli", "opencode")
		assertLineContains(t, shown.stdout, "Destinos:", "claude-code", "kiro-cli", "opencode")
		assertLineContains(t, shown.stdout, "Después, recarga", "claude-code", "kiro-cli", "opencode")
		if !strings.Contains(shown.stdout, "dejarán de verla") || !strings.Contains(shown.stdout, "kiro-cli") {
			t.Fatalf("unlink preview lacks shared-folder warning naming kiro-cli:\n%s", shown.stdout)
		}
	})

	t.Run("B1 reverse claude symlinked to kiro keeps opencode in link targets and reload", func(t *testing.T) {
		m := newMachine(t)
		m.h.WriteFile(".agents/skills/alpha/SKILL.md", graphtest.SkillMD("alpha", "alpha skill"))
		m.h.Symlink(".kiro/skills/alpha", "../../.agents/skills/alpha")
		_ = os.RemoveAll(m.h.Path(".claude/skills"))
		m.h.Symlink(".claude/skills", "../.kiro/skills")

		shown := m.ok("skills", "unlink", "alpha", "--from", "claude-code", "--dry-run")
		assertLineContains(t, shown.stdout, "/.kiro/skills/alpha →", "claude-code", "kiro-cli", "opencode")
		assertLineContains(t, shown.stdout, "Destinos:", "claude-code", "kiro-cli", "opencode")
		assertLineContains(t, shown.stdout, "Después, recarga", "claude-code", "kiro-cli", "opencode")
		if !strings.Contains(shown.stdout, "dejarán de verla") || !strings.Contains(shown.stdout, "kiro-cli") || !strings.Contains(shown.stdout, "opencode") {
			t.Fatalf("reverse unlink preview lacks warning naming kiro-cli and opencode:\n%s", shown.stdout)
		}
	})

	t.Run("B1 link to claude names shared kiro-cli everywhere and warns", func(t *testing.T) {
		m := newMachine(t)
		m.h.WriteFile(".agents/skills/alpha/SKILL.md", graphtest.SkillMD("alpha", "alpha skill"))
		_ = os.RemoveAll(m.h.Path(".kiro/skills"))
		m.h.Symlink(".kiro/skills", "../.claude/skills")

		shown := m.ok("skills", "link", "alpha", "--to", "claude-code", "--dry-run")
		assertLineContains(t, shown.stdout, "/.claude/skills/alpha →", "claude-code", "kiro-cli", "opencode")
		assertLineContains(t, shown.stdout, "Destinos:", "claude-code", "kiro-cli", "opencode")
		assertLineContains(t, shown.stdout, "Después, recarga", "claude-code", "kiro-cli", "opencode")
		if !strings.Contains(shown.stdout, "la verán") || !strings.Contains(shown.stdout, "kiro-cli") {
			t.Fatalf("link preview lacks shared-folder warning naming kiro-cli:\n%s", shown.stdout)
		}
	})

	t.Run("B1 enable names shared kiro-cli everywhere", func(t *testing.T) {
		m := setupSharedDirMachine(t, ".kiro/skills", "../.claude/skills")
		m.approve("skills", "disable", "alpha")
		shown := m.ok("skills", "enable", "alpha", "--dry-run")
		assertLineContains(t, shown.stdout, "/.claude/skills/alpha →", "claude-code", "kiro-cli", "opencode")
		assertLineContains(t, shown.stdout, "Destinos:", "claude-code", "kiro-cli", "opencode")
		assertLineContains(t, shown.stdout, "Después, recarga", "claude-code", "kiro-cli", "opencode")
	})

	t.Run("B1 install to claude names shared kiro-cli everywhere and warns", func(t *testing.T) {
		m := setupSharedDirMachine(t, ".kiro", ".claude")
		m.publishTool()
		shown := m.ok("skills", "install", "acme/tools", "--to", "claude-code", "--dry-run")
		assertLineContains(t, shown.stdout, "/.claude/skills/tidy →", "claude-code", "kiro-cli", "opencode")
		assertLineContains(t, shown.stdout, "Destinos:", "claude-code", "kiro-cli", "opencode")
		assertLineContains(t, shown.stdout, "Después, recarga", "claude-code", "kiro-cli", "opencode")
		if !strings.Contains(shown.stdout, "la verán") || !strings.Contains(shown.stdout, "kiro-cli") {
			t.Fatalf("install preview lacks shared-folder warning naming kiro-cli:\n%s", shown.stdout)
		}
	})

	t.Run("enable disabled skill whose two dirs were later merged refuses cleanly", func(t *testing.T) {
		m := newMachine(t)
		m.h.WriteFile(".agents/skills/alpha/SKILL.md", graphtest.SkillMD("alpha", "alpha skill"))
		m.h.Symlink(".claude/skills/alpha", "../../.agents/skills/alpha")
		m.h.Symlink(".kiro/skills/alpha", "../../.agents/skills/alpha")
		m.approve("skills", "disable", "alpha")

		_ = os.RemoveAll(m.h.Path(".kiro/skills"))
		m.h.Symlink(".kiro/skills", "../.claude/skills")
		before := treeSnapshot(t, m.h.Root(), m.h.Path(".local"))

		r := m.run("", "skills", "enable", "alpha", "--dry-run")
		if r.code == 0 {
			t.Fatalf("expected enable to be refused, got stdout:\n%s", r.stdout)
		}
		if !strings.Contains(r.stderr, "Separa") || !strings.Contains(r.stderr, "elimina") {
			t.Fatalf("expected actionable refusal message, got stderr:\n%s", r.stderr)
		}
		assertNoPendingV2(t, m)
		if after := treeSnapshot(t, m.h.Root(), m.h.Path(".local")); after != before {
			t.Fatalf("refused enable touched disk")
		}
	})
}

func assertLineContains(t *testing.T, out, prefix string, wants ...string) {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, prefix) {
			for _, w := range wants {
				if !strings.Contains(line, w) {
					t.Errorf("line %q lacks %q\nfull output:\n%s", line, w, out)
				}
			}
			return
		}
	}
	t.Fatalf("no line matching %q in output:\n%s", prefix, out)
}
