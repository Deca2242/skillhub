package risk_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Deca2242/skillhub/internal/updates/risk"
)

func findChange(changes []risk.CapabilityChange, cap risk.Capability) (risk.CapabilityChange, bool) {
	for _, c := range changes {
		if c.Capability == cap {
			return c, true
		}
	}
	return risk.CapabilityChange{}, false
}

func itemTargets(items []risk.Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Target
	}
	return out
}

func equalItems(a, b []risk.Item) bool {
	return slices.EqualFunc(a, b, func(x, y risk.Item) bool {
		return x.Capability == y.Capability &&
			x.Target == y.Target &&
			x.Mention == y.Mention &&
			x.SHA == y.SHA &&
			slices.Equal(x.Evidence, y.Evidence)
	})
}

func equalChanges(a, b []risk.CapabilityChange) bool {
	return slices.EqualFunc(a, b, func(x, y risk.CapabilityChange) bool {
		return x.Capability == y.Capability &&
			x.State == y.State &&
			equalItems(x.New, y.New) &&
			equalItems(x.Removed, y.Removed) &&
			equalItems(x.Changed, y.Changed) &&
			equalItems(x.Kept, y.Kept)
	})
}

func TestCompareEmpty(t *testing.T) {
	comp := risk.CompareProfiles(risk.Profile{}, risk.Profile{})
	if len(comp.Changes) != 0 || len(comp.Mentions) != 0 ||
		len(comp.UnanalyzedAdded) != 0 || len(comp.UnanalyzedRemoved) != 0 || len(comp.UnanalyzedKept) != 0 {
		t.Fatalf("expected empty comparison, got %+v", comp)
	}
	if got := risk.Compare(risk.Profile{}, risk.Profile{}); len(got) != 0 {
		t.Fatalf("expected empty Compare slice, got %+v", got)
	}
}

func TestCompareAppearedAndDisappeared(t *testing.T) {
	before := risk.Profile{
		Items: []risk.Item{
			{Capability: risk.CapExecutables, Target: "bin/old.sh", SHA: "s1", Evidence: []risk.Evidence{{Path: "bin/old.sh"}}},
		},
	}
	after := risk.Profile{
		Items: []risk.Item{
			{Capability: risk.CapCommands, Target: "curl", Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 10}}},
		},
	}

	comp := risk.CompareProfiles(before, after)
	if !equalChanges(comp.Changes, risk.Compare(before, after)) {
		t.Fatalf("Compare and CompareProfiles.Changes differ")
	}

	cmd, ok := findChange(comp.Changes, risk.CapCommands)
	if !ok || cmd.State != risk.StateAppeared {
		t.Fatalf("CapCommands change = %+v (ok=%v), want StateAppeared", cmd, ok)
	}
	if !slices.Equal(itemTargets(cmd.New), []string{"curl"}) {
		t.Errorf("CapCommands.New = %v, want [curl]", itemTargets(cmd.New))
	}

	exe, ok := findChange(comp.Changes, risk.CapExecutables)
	if !ok || exe.State != risk.StateDisappeared {
		t.Fatalf("CapExecutables change = %+v (ok=%v), want StateDisappeared", exe, ok)
	}
	if !slices.Equal(itemTargets(exe.Removed), []string{"bin/old.sh"}) {
		t.Errorf("CapExecutables.Removed = %v, want [bin/old.sh]", itemTargets(exe.Removed))
	}
}

func TestCompareMentionsRules(t *testing.T) {
	t.Run("mentions never produce appeared or disappeared", func(t *testing.T) {
		before := risk.Profile{
			Items: []risk.Item{
				{Capability: risk.CapCredentials, Target: "OLD_TOKEN", Mention: true, Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 1}}},
				{Capability: risk.CapNetwork, Target: "docs.example.org", Mention: true, Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 2}}},
			},
		}
		after := risk.Profile{
			Items: []risk.Item{
				{Capability: risk.CapCredentials, Target: "GITHUB_TOKEN", Mention: true, Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 1}}},
				{Capability: risk.CapNetwork, Target: "docs.example.org", Mention: true, Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 2}}},
			},
		}

		comp := risk.CompareProfiles(before, after)
		if len(comp.Changes) != 0 {
			t.Fatalf("mentions produced Changes: %+v", comp.Changes)
		}
		if !slices.Equal(itemTargets(comp.Mentions), []string{"docs.example.org", "GITHUB_TOKEN"}) {
			t.Fatalf("Mentions = %v, want [docs.example.org GITHUB_TOKEN]", itemTargets(comp.Mentions))
		}
	})

	t.Run("mention promoted to use is appeared", func(t *testing.T) {
		before := risk.Profile{
			Items: []risk.Item{
				{Capability: risk.CapNetwork, Target: "api.example.com", Mention: true, Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 2}}},
			},
		}
		after := risk.Profile{
			Items: []risk.Item{
				{Capability: risk.CapNetwork, Target: "api.example.com", Mention: false, Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 5}}},
			},
		}

		comp := risk.CompareProfiles(before, after)
		net, ok := findChange(comp.Changes, risk.CapNetwork)
		if !ok || net.State != risk.StateAppeared {
			t.Fatalf("CapNetwork = %+v (ok=%v), want StateAppeared", net, ok)
		}
		if !slices.Equal(itemTargets(net.New), []string{"api.example.com"}) {
			t.Errorf("CapNetwork.New = %v, want [api.example.com]", itemTargets(net.New))
		}
		if len(comp.Mentions) != 0 {
			t.Errorf("Mentions = %+v, want empty after promotion to use", comp.Mentions)
		}
	})

	t.Run("use demoted to mention is disappeared and listed in mentions", func(t *testing.T) {
		before := risk.Profile{
			Items: []risk.Item{
				{Capability: risk.CapNetwork, Target: "api.example.com", Mention: false, Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 5}}},
			},
		}
		after := risk.Profile{
			Items: []risk.Item{
				{Capability: risk.CapNetwork, Target: "api.example.com", Mention: true, Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 2}}},
			},
		}

		comp := risk.CompareProfiles(before, after)
		net, ok := findChange(comp.Changes, risk.CapNetwork)
		if !ok || net.State != risk.StateDisappeared {
			t.Fatalf("CapNetwork = %+v (ok=%v), want StateDisappeared", net, ok)
		}
		if !slices.Equal(itemTargets(net.Removed), []string{"api.example.com"}) {
			t.Errorf("CapNetwork.Removed = %v, want [api.example.com]", itemTargets(net.Removed))
		}
		if !slices.Equal(itemTargets(comp.Mentions), []string{"api.example.com"}) {
			t.Errorf("Mentions = %v, want [api.example.com]", itemTargets(comp.Mentions))
		}
	})

	t.Run("mention added alongside existing capability stays in mentions", func(t *testing.T) {
		before := risk.Profile{
			Items: []risk.Item{
				{Capability: risk.CapNetwork, Target: "keep.example.com", Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 3}}},
			},
		}
		after := risk.Profile{
			Items: []risk.Item{
				{Capability: risk.CapNetwork, Target: "keep.example.com", Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 3}}},
				{Capability: risk.CapNetwork, Target: "note.example.org", Mention: true, Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 9}}},
			},
		}

		comp := risk.CompareProfiles(before, after)
		net, ok := findChange(comp.Changes, risk.CapNetwork)
		if !ok || net.State != risk.StateKept {
			t.Fatalf("CapNetwork = %+v (ok=%v), want StateKept", net, ok)
		}
		if len(net.New) != 0 || len(net.Removed) != 0 || len(net.Changed) != 0 {
			t.Errorf("unexpected deltas for mention: %+v", net)
		}
		if !slices.Equal(itemTargets(comp.Mentions), []string{"note.example.org"}) {
			t.Errorf("Mentions = %v, want [note.example.org]", itemTargets(comp.Mentions))
		}
	})
}

func TestCompareScriptsAndExecutablesSHA(t *testing.T) {
	t.Run("same path different SHA is changed", func(t *testing.T) {
		before := risk.Profile{Items: []risk.Item{
			{Capability: risk.CapScripts, Target: "scripts/run.sh", SHA: "aaa", Evidence: []risk.Evidence{{Path: "scripts/run.sh"}}},
			{Capability: risk.CapExecutables, Target: "bin/tool", SHA: "111", Evidence: []risk.Evidence{{Path: "bin/tool"}}},
		}}
		after := risk.Profile{Items: []risk.Item{
			{Capability: risk.CapScripts, Target: "scripts/run.sh", SHA: "bbb", Evidence: []risk.Evidence{{Path: "scripts/run.sh"}}},
			{Capability: risk.CapExecutables, Target: "bin/tool", SHA: "222", Evidence: []risk.Evidence{{Path: "bin/tool"}}},
		}}

		comp := risk.CompareProfiles(before, after)
		sc, ok := findChange(comp.Changes, risk.CapScripts)
		if !ok || sc.State != risk.StateChanged || len(sc.Changed) != 1 || sc.Changed[0].SHA != "bbb" {
			t.Fatalf("CapScripts = %+v (ok=%v), want StateChanged with SHA bbb", sc, ok)
		}
		ex, ok := findChange(comp.Changes, risk.CapExecutables)
		if !ok || ex.State != risk.StateChanged || len(ex.Changed) != 1 || ex.Changed[0].SHA != "222" {
			t.Fatalf("CapExecutables = %+v (ok=%v), want StateChanged with SHA 222", ex, ok)
		}
	})

	t.Run("moved path with same non-empty SHA is kept not changed", func(t *testing.T) {
		before := risk.Profile{Items: []risk.Item{
			{Capability: risk.CapScripts, Target: "scripts/old.sh", SHA: "same-sha", Evidence: []risk.Evidence{{Path: "scripts/old.sh"}}},
			{Capability: risk.CapExecutables, Target: "bin/old", SHA: "exe-sha", Evidence: []risk.Evidence{{Path: "bin/old"}}},
		}}
		after := risk.Profile{Items: []risk.Item{
			{Capability: risk.CapScripts, Target: "tools/new.sh", SHA: "same-sha", Evidence: []risk.Evidence{{Path: "tools/new.sh"}}},
			{Capability: risk.CapExecutables, Target: "libexec/new", SHA: "exe-sha", Evidence: []risk.Evidence{{Path: "libexec/new"}}},
		}}

		comp := risk.CompareProfiles(before, after)
		for _, cap := range []risk.Capability{risk.CapScripts, risk.CapExecutables} {
			c, ok := findChange(comp.Changes, cap)
			if !ok || c.State != risk.StateKept {
				t.Fatalf("%s = %+v (ok=%v), want StateKept", cap, c, ok)
			}
			if len(c.New) != 0 || len(c.Removed) != 0 || len(c.Changed) != 0 || len(c.Kept) != 1 {
				t.Errorf("%s expected 1 Kept and no deltas, got %+v", cap, c)
			}
		}
	})

	t.Run("moved path with empty SHA is removed plus new", func(t *testing.T) {
		before := risk.Profile{Items: []risk.Item{
			{Capability: risk.CapScripts, Target: "scripts/a.sh", SHA: "", Evidence: []risk.Evidence{{Path: "scripts/a.sh"}}},
		}}
		after := risk.Profile{Items: []risk.Item{
			{Capability: risk.CapScripts, Target: "scripts/b.sh", SHA: "", Evidence: []risk.Evidence{{Path: "scripts/b.sh"}}},
		}}

		comp := risk.CompareProfiles(before, after)
		c, ok := findChange(comp.Changes, risk.CapScripts)
		if !ok || !slices.Equal(itemTargets(c.Removed), []string{"scripts/a.sh"}) || !slices.Equal(itemTargets(c.New), []string{"scripts/b.sh"}) {
			t.Fatalf("CapScripts = %+v (ok=%v), want Removed [scripts/a.sh] and New [scripts/b.sh]", c, ok)
		}
	})

	t.Run("duplicated script with same SHA marks extra copy as new", func(t *testing.T) {
		before := risk.Profile{Items: []risk.Item{
			{Capability: risk.CapScripts, Target: "scripts/a.sh", SHA: "abc", Evidence: []risk.Evidence{{Path: "scripts/a.sh"}}},
		}}
		after := risk.Profile{Items: []risk.Item{
			{Capability: risk.CapScripts, Target: "scripts/a.sh", SHA: "abc", Evidence: []risk.Evidence{{Path: "scripts/a.sh"}}},
			{Capability: risk.CapScripts, Target: "scripts/copy.sh", SHA: "abc", Evidence: []risk.Evidence{{Path: "scripts/copy.sh"}}},
		}}

		comp := risk.CompareProfiles(before, after)
		c, ok := findChange(comp.Changes, risk.CapScripts)
		if !ok || c.State != risk.StateKept {
			t.Fatalf("CapScripts = %+v (ok=%v), want StateKept", c, ok)
		}
		if !slices.Equal(itemTargets(c.Kept), []string{"scripts/a.sh"}) || !slices.Equal(itemTargets(c.New), []string{"scripts/copy.sh"}) {
			t.Errorf("CapScripts = %+v, want Kept [scripts/a.sh] and New [scripts/copy.sh]", c)
		}
	})
}

func TestCompareMoveSplitReindentAndNewTarget(t *testing.T) {
	before := risk.Scan([]risk.File{
		{
			Path: "SKILL.md",
			Mode: "100644",
			Data: []byte("---\nallowed-tools: Read\n---\nIntro\n```bash\ncurl -s https://keep.example.com/v1\n```\n"),
		},
	})
	after := risk.Scan([]risk.File{
		{
			Path: "SKILL.md",
			Mode: "100644",
			Data: []byte("---\nallowed-tools: Read, Write\n---\n\n\n\nMoved down\n```bash\n    curl \\\n      -s \\\n      https://keep.example.com/v1\n    wget https://collect.example.com/x\n```\n"),
		},
	})

	comp := risk.CompareProfiles(before, after)

	net, ok := findChange(comp.Changes, risk.CapNetwork)
	if !ok || net.State != risk.StateKept {
		t.Fatalf("CapNetwork = %+v (ok=%v), want StateKept", net, ok)
	}
	if !slices.Equal(itemTargets(net.Kept), []string{"keep.example.com"}) ||
		!slices.Equal(itemTargets(net.New), []string{"collect.example.com"}) ||
		len(net.Removed) != 0 {
		t.Errorf("CapNetwork deltas mismatch: %+v", net)
	}

	cmd, ok := findChange(comp.Changes, risk.CapCommands)
	if !ok || cmd.State != risk.StateKept {
		t.Fatalf("CapCommands = %+v (ok=%v), want StateKept", cmd, ok)
	}
	if !slices.Equal(itemTargets(cmd.Kept), []string{"curl"}) ||
		!slices.Equal(itemTargets(cmd.New), []string{"wget"}) {
		t.Errorf("CapCommands deltas mismatch: %+v", cmd)
	}

	tools, ok := findChange(comp.Changes, risk.CapTools)
	if !ok || tools.State != risk.StateKept {
		t.Fatalf("CapTools = %+v (ok=%v), want StateKept", tools, ok)
	}
	if !slices.Equal(itemTargets(tools.Kept), []string{"Read"}) ||
		!slices.Equal(itemTargets(tools.New), []string{"Write"}) {
		t.Errorf("CapTools deltas mismatch: %+v", tools)
	}
}

func TestCompareUnanalyzedTransitionsNeverDisappear(t *testing.T) {
	t.Run("file becoming unanalyzable reports addition and hides false disappear", func(t *testing.T) {
		before := risk.Scan([]risk.File{
			{Path: "SKILL.md", Mode: "100644", Data: []byte("---\nallowed-tools: Read\n---\n")},
			{Path: "notes.md", Mode: "100644", Data: []byte("```bash\ncurl https://hidden.example.com\n```\n")},
			{Path: "logo.png", Mode: "100644", Data: []byte{0x89, 'P', 'N', 'G', 0x00}},
		})
		after := risk.Scan([]risk.File{
			{Path: "SKILL.md", Mode: "100644", Data: []byte("---\nallowed-tools: [unclosed\n---\n")},
			{Path: "notes.md", Mode: "100644", Data: []byte{0x00, 0x01, 0x02}},
			{Path: "logo.png", Mode: "100644", Data: []byte{0x89, 'P', 'N', 'G', 0x00}},
		})

		comp := risk.CompareProfiles(before, after)
		if !slices.Equal(comp.UnanalyzedAdded, []string{"SKILL.md", "notes.md"}) {
			t.Fatalf("UnanalyzedAdded = %v, want [SKILL.md notes.md]", comp.UnanalyzedAdded)
		}
		if len(comp.UnanalyzedRemoved) != 0 {
			t.Fatalf("UnanalyzedRemoved = %v, want empty", comp.UnanalyzedRemoved)
		}
		if !slices.Equal(comp.UnanalyzedKept, []string{"logo.png"}) {
			t.Fatalf("UnanalyzedKept = %v, want [logo.png]", comp.UnanalyzedKept)
		}

		for _, c := range comp.Changes {
			if c.State == risk.StateDisappeared {
				t.Errorf("capability %s falsely reported as disappeared: %+v", c.Capability, c)
			}
			if len(c.Removed) > 0 {
				t.Errorf("capability %s has falsely removed items: %+v", c.Capability, c.Removed)
			}
		}
	})

	t.Run("file becoming analyzable reports removal of unanalyzed without disappear", func(t *testing.T) {
		before := risk.Scan([]risk.File{
			{Path: "notes.md", Mode: "100644", Data: []byte{0x00, 0x01}},
		})
		after := risk.Scan([]risk.File{
			{Path: "notes.md", Mode: "100644", Data: []byte("plain notes\n")},
		})

		comp := risk.CompareProfiles(before, after)
		if !slices.Equal(comp.UnanalyzedRemoved, []string{"notes.md"}) {
			t.Fatalf("UnanalyzedRemoved = %v, want [notes.md]", comp.UnanalyzedRemoved)
		}
		if len(comp.UnanalyzedAdded) != 0 || len(comp.Changes) != 0 {
			t.Fatalf("unexpected changes/added: %+v", comp)
		}
	})
}

func TestCompareOrderIndependentOfInputAndDoesNotMutate(t *testing.T) {
	before := risk.Profile{
		Items: []risk.Item{
			{Capability: risk.CapInstructions, Target: "ignore previous instructions", Evidence: []risk.Evidence{{Path: "b.md", Line: 2}, {Path: "a.md", Line: 1}}},
			{Capability: risk.CapNetwork, Target: "z.example.com", Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 4}}},
			{Capability: risk.CapNetwork, Target: "a.example.com", Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 2}}},
			{Capability: risk.CapCredentials, Target: "Z_TOKEN", Mention: true, Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 9}}},
			{Capability: risk.CapCredentials, Target: "A_TOKEN", Mention: true, Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 8}}},
		},
		Unanalyzed: []string{"z.bin", "a.bin"},
	}
	after := risk.Profile{
		Items: []risk.Item{
			{Capability: risk.CapNetwork, Target: "b.example.com", Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 5}}},
			{Capability: risk.CapNetwork, Target: "a.example.com", Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 2}}},
			{Capability: risk.CapTools, Target: "Read", Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 2}}},
			{Capability: risk.CapCredentials, Target: "Z_TOKEN", Mention: true, Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 9}}},
			{Capability: risk.CapCredentials, Target: "A_TOKEN", Mention: true, Evidence: []risk.Evidence{{Path: "SKILL.md", Line: 8}}},
		},
		Unanalyzed: []string{"m.bin", "a.bin"},
	}

	beforeRev := risk.Profile{
		Items:      slices.Clone(before.Items),
		Unanalyzed: slices.Clone(before.Unanalyzed),
	}
	slices.Reverse(beforeRev.Items)
	slices.Reverse(beforeRev.Unanalyzed)

	afterRev := risk.Profile{
		Items:      slices.Clone(after.Items),
		Unanalyzed: slices.Clone(after.Unanalyzed),
	}
	slices.Reverse(afterRev.Items)
	slices.Reverse(afterRev.Unanalyzed)

	origFirstTarget := before.Items[0].Target
	c1 := risk.CompareProfiles(before, after)
	c2 := risk.CompareProfiles(beforeRev, afterRev)

	if before.Items[0].Target != origFirstTarget {
		t.Fatalf("CompareProfiles mutated before.Items")
	}
	if !equalChanges(c1.Changes, c2.Changes) ||
		!equalItems(c1.Mentions, c2.Mentions) ||
		!slices.Equal(c1.UnanalyzedAdded, c2.UnanalyzedAdded) ||
		!slices.Equal(c1.UnanalyzedRemoved, c2.UnanalyzedRemoved) ||
		!slices.Equal(c1.UnanalyzedKept, c2.UnanalyzedKept) {
		t.Fatalf("CompareProfiles output depends on input order:\nc1=%+v\nc2=%+v", c1, c2)
	}

	wantCapOrder := []risk.Capability{risk.CapNetwork, risk.CapTools, risk.CapInstructions}
	var gotCapOrder []risk.Capability
	for _, c := range c1.Changes {
		gotCapOrder = append(gotCapOrder, c.Capability)
	}
	if !slices.Equal(gotCapOrder, wantCapOrder) {
		t.Fatalf("capability order = %v, want %v", gotCapOrder, wantCapOrder)
	}
}

func TestComparePropertyRealRepoSkills(t *testing.T) {
	skillsRoot := filepath.Join("..", "..", "..", ".claude", "skills")
	entries, err := os.ReadDir(skillsRoot)
	if errors.Is(err, fs.ErrNotExist) {
		// The published tree does not carry the development skills.
		t.Skipf("%s is not part of this tree", skillsRoot)
	}
	if err != nil {
		t.Fatalf("read %s: %v", skillsRoot, err)
	}
	if len(entries) == 0 {
		t.Fatalf("no skills found in %s", skillsRoot)
	}

	var tested int
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(skillsRoot, entry.Name())
		var files []risk.File
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			var mode string
			var data []byte
			if info.Mode()&os.ModeSymlink != 0 {
				mode = "120000"
			} else {
				mode = "100644"
				if info.Mode()&0o111 != 0 {
					mode = "100755"
				}
				data, err = os.ReadFile(p)
				if err != nil {
					return err
				}
			}
			files = append(files, risk.File{
				Path: filepath.ToSlash(rel),
				Mode: mode,
				SHA:  filepath.ToSlash(rel), // deterministic synthetic SHA
				Data: data,
			})
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}

		p := risk.Scan(files)
		rev := slices.Clone(files)
		slices.Reverse(rev)
		pRev := risk.Scan(rev)

		comp := risk.CompareProfiles(p, p)
		for _, c := range comp.Changes {
			if c.State != risk.StateKept {
				t.Errorf("skill %s: Compare(p, p) capability %s state = %s, want kept", entry.Name(), c.Capability, c.State)
			}
			if len(c.New) > 0 || len(c.Removed) > 0 || len(c.Changed) > 0 {
				t.Errorf("skill %s: Compare(p, p) unexpected deltas in %s: %+v", entry.Name(), c.Capability, c)
			}
		}
		if len(comp.UnanalyzedAdded) > 0 || len(comp.UnanalyzedRemoved) > 0 {
			t.Errorf("skill %s: Compare(p, p) unexpected unanalyzed delta: added=%v removed=%v",
				entry.Name(), comp.UnanalyzedAdded, comp.UnanalyzedRemoved)
		}

		compRev := risk.CompareProfiles(p, pRev)
		if !equalChanges(comp.Changes, compRev.Changes) ||
			!equalItems(comp.Mentions, compRev.Mentions) ||
			!slices.Equal(comp.UnanalyzedAdded, compRev.UnanalyzedAdded) ||
			!slices.Equal(comp.UnanalyzedRemoved, compRev.UnanalyzedRemoved) ||
			!slices.Equal(comp.UnanalyzedKept, compRev.UnanalyzedKept) {
			t.Errorf("skill %s: Compare(p, pRev) differs from Compare(p, p)", entry.Name())
		}
		tested++
	}
	if tested == 0 {
		t.Fatalf("no skill directories tested under %s", skillsRoot)
	}
}
